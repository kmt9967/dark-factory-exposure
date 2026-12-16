package journal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func open(t *testing.T, dir string) (*Journal, []string) {
	t.Helper()
	var got []string
	j, err := Open(dir, func(r []byte) error { got = append(got, string(r)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.file.Close() })
	return j, got
}

func contents(t *testing.T, blocks []Block) []string {
	t.Helper()
	var got []string
	for _, b := range blocks {
		if err := b.Records(func(r []byte) error { got = append(got, string(r)); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

// Records are kept in order over blocks, restarts and imports, also when they are empty or
// larger than a block.
func TestRecordsComeBackInOrder(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	var want []string
	add := func(n, size int) {
		for range n {
			r := fmt.Sprintf("%d:%s", len(want), bytes.Repeat([]byte("x"), size))
			want = append(want, r)
			if err := j.Append([]byte(r)); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(got []string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%d records, want %d", len(got), len(want))
		}
	}
	add(700, 1000)
	add(2, 2*blockSize)
	add(3, 0)
	check(contents(t, j.Blocks()))
	j.Close()

	j, got := open(t, dir)
	check(got)
	add(5, 10)
	blocks := j.Blocks()
	j.Close()

	decoded, err := DecodeDocument(EncodeDocument(blocks))
	if err != nil {
		t.Fatal(err)
	}
	check(contents(t, decoded))
	if j, err = Create(dir, decoded); err != nil {
		t.Fatal(err)
	}
	add(5, 10)
	check(contents(t, j.Blocks()))
	if got := contents(t, blocks); len(got) != len(want)-5 {
		t.Errorf("blocks handed out earlier now hold %d records", len(got))
	}
}

// A write cut off at any byte loses that record only, and the journal goes on.
func TestHalfWrittenTailIsDropped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	j, _ := open(t, dir)
	j.Append([]byte("first"))
	good := j.size
	j.Append([]byte("second"))
	j.Close()
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for cut := good; cut < int64(len(whole)); cut++ {
		for _, tail := range [][]byte{nil, make([]byte, 40)} { // a lost page reads as zeros
			os.WriteFile(path, append(bytes.Clone(whole[:cut]), tail...), 0o644)
			j, got := open(t, dir)
			if !reflect.DeepEqual(got, []string{"first"}) {
				t.Fatalf("cut at %d: %q", cut, got)
			}
			j.Append([]byte("third"))
			j.Close()
			if _, got := open(t, dir); !reflect.DeepEqual(got, []string{"first", "third"}) {
				t.Fatalf("after a cut at %d: %q", cut, got)
			}
		}
	}
}

func TestAnUnfinishedReplacementIsIgnored(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	j.Append([]byte("kept"))
	os.WriteFile(filepath.Join(dir, tempName), []byte(signature), 0o644)
	if _, got := open(t, dir); !reflect.DeepEqual(got, []string{"kept"}) {
		t.Fatalf("%q", got)
	}
}

func TestOpenRefusesWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, fileName), []byte("something else entirely"), 0o644)
	if _, err := Open(dir, nil); err == nil {
		t.Error("opened a file that is not a journal")
	}
	j, err := Create(dir, BlocksOf([]byte("a")))
	if err != nil {
		t.Fatal(err)
	}
	j.Close()
	if _, err := Open(dir, func([]byte) error { return errors.New("no") }); err == nil {
		t.Error("ignored a record that could not be replayed")
	}
}
