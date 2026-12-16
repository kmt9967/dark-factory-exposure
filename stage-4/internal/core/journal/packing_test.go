package journal

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

// large returns a record of size bytes, different for every i, that hardly compresses.
func large(i, size int) []byte {
	r := rand.New(rand.NewPCG(uint64(i), 1))
	record := make([]byte, size)
	for k := range record {
		record[k] = byte(r.Uint32())
	}
	return record
}

// While blocks wait for their compression nothing else waits for them: records are appended,
// found, shipped and, after a restart, all there.
func TestRecordsAreThereBeforeTheyAreCompressed(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	j.turn <- struct{}{} // no block is compressed from here on

	var want []string
	var places []Place
	var finds []func() ([]byte, error)
	add := func(record []byte) {
		at, err := j.Append(record[:len(record)/2], record[len(record)/2:])
		if err != nil {
			t.Fatal(err)
		}
		want, places, finds = append(want, string(record)), append(places, at), append(finds, j.Find(at))
	}
	for i := range 6 {
		add(large(i, 2*blockSize))
		add([]byte(fmt.Sprint("small ", i)))
	}
	if len(j.blocks) != 0 || len(j.packing) != 6 {
		t.Fatalf("%d blocks and %d waiting, want 0 and 6", len(j.blocks), len(j.packing))
	}
	check := func() {
		t.Helper()
		for i := range places {
			for _, read := range []func() ([]byte, error){j.Find(places[i]), finds[i]} {
				if r, err := read(); err != nil || string(r) != want[i] {
					t.Fatalf("record %d: %d bytes, %v", i, len(r), err)
				}
			}
		}
	}
	check()
	if _, got := open(t, dir); !reflect.DeepEqual(got, want) { // as after a kill
		t.Fatalf("a restart finds %d records, want %d", len(got), len(want))
	}

	shipped, then := j.Blocks(), len(want)
	add([]byte("after the export began"))
	<-j.turn
	if got := contents(t, shipped()); !reflect.DeepEqual(got, want[:then]) {
		t.Errorf("shipped %d records, want %d", len(got), then)
	}
	for i := range 3 { // the compressed ones become blocks
		add(large(100+i, blockSize))
	}
	if len(j.blocks) == 0 {
		t.Error("no block was taken over")
	}
	check()
	if got := contents(t, j.Blocks()()); !reflect.DeepEqual(got, want) {
		t.Errorf("%d records in the blocks, want %d", len(got), len(want))
	}
	j.Close()
}

// However fast records come, what waits for its compression stays bounded.
func TestWaitingBlocksAreBounded(t *testing.T) {
	j, _ := open(t, t.TempDir())
	defer j.Close()
	record := large(1, 4<<20)
	for i := range maxUnpacked/len(record) + 4 {
		if _, err := j.Append(record); err != nil {
			t.Fatal(err)
		}
		waiting := 0
		for _, p := range j.packing {
			waiting += len(p.content)
		}
		if waiting != j.unpacked || waiting > maxUnpacked {
			t.Fatalf("after %d records %d bytes wait, counted as %d", i+1, waiting, j.unpacked)
		}
	}
	for _, r := range contents(t, j.Blocks()()) {
		if !bytes.Equal([]byte(r), record) {
			t.Fatal("a record changed")
		}
	}
}
