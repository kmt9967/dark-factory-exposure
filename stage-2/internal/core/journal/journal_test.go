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

func asText(r []byte) (string, error) { return string(r), nil }

func open(t *testing.T, dir string) (*Journal, []string) {
	t.Helper()
	var got []string
	j, err := Open(dir, asText, func(r string, _ Place) error { got = append(got, r); return nil })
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
			if _, err := j.Append([]byte(r)); err != nil {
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
	check(contents(t, j.Blocks()()))
	j.Close()

	j, got := open(t, dir)
	check(got)
	add(5, 10)
	blocks := j.Blocks()()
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
	check(contents(t, j.Blocks()()))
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
	nothing := func(string, Place) error { return nil }
	if _, err := Open(dir, asText, nothing); err == nil {
		t.Error("opened a file that is not a journal")
	}
	j, err := Create(dir, BlocksOf([]byte("a")))
	if err != nil {
		t.Fatal(err)
	}
	j.Close()
	no := errors.New("no")
	if _, err := Open(dir, asText, func(string, Place) error { return no }); !errors.Is(err, no) {
		t.Errorf("a record that cannot be applied: %v", err)
	}
	if _, err := Open(dir, func([]byte) (string, error) { return "", no }, nothing); !errors.Is(err, no) {
		t.Errorf("a record that cannot be read: %v", err)
	}

	path := filepath.Join(dir, fileName)
	whole, _ := os.ReadFile(path)
	later := appendFrame(whole, 'z', []byte("from a later version"))
	os.WriteFile(path, later, 0o644)
	if _, err := Open(dir, asText, nothing); !errors.Is(err, errUnknownFrame) {
		t.Errorf("an unknown frame: %v", err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, later) {
		t.Error("the file was changed")
	}
}

// Blocks are unpacked several at a time, but their records are applied one by one in order, and
// none after the first that fails.
func TestReplayKeepsTheOrder(t *testing.T) {
	var blocks []Block
	for i := range 60 {
		blocks = append(blocks, BlocksOf([]byte(fmt.Sprint(2*i)), []byte(fmt.Sprint(2*i+1)))...)
	}
	no := errors.New("no")
	for _, last := range []int{0, 1, 57, 119, 120} {
		next := 0
		err := Replay(blocks, asText, func(r string, _ Place) error {
			if r != fmt.Sprint(next) {
				t.Fatalf("got %s, want %d", r, next)
			}
			if next == last {
				return no
			}
			next++
			return nil
		})
		if next != last || (err != nil) != (last < 120) {
			t.Errorf("ended after %d of %d: %v", next, last, err)
		}
	}
}

// Every record is found again at its place, wherever it has moved to since.
func TestPlacesStayRight(t *testing.T) {
	dir := t.TempDir()
	j, _ := open(t, dir)
	var want []string
	var places []Place
	add := func(n int) {
		for range n {
			r := fmt.Sprintf("%d:%s:end %d", len(want), bytes.Repeat([]byte("x"), 900), len(want))
			at, err := j.Append([]byte(r))
			if err != nil {
				t.Fatal(err)
			}
			want, places = append(want, r), append(places, at)
		}
	}
	check := func() {
		t.Helper()
		for i := 0; i < len(want); i += 1 + i%53 { // reading one unpacks its block
			whole, err := j.Find(places[i])()
			if err != nil || string(whole) != want[i] {
				t.Fatalf("record %d: %q, %v", i, whole, err)
			}
			end := fmt.Sprint("end ", i)
			if tail, err := j.Find(places[i].Tail(len(end)))(); err != nil || string(tail) != end {
				t.Fatalf("the end of record %d: %q, %v", i, tail, err)
			}
		}
	}
	again := func() {
		t.Helper()
		j.Close()
		places = nil
		var err error
		if j, err = Open(dir, asText, func(_ string, at Place) error { places = append(places, at); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	add(700)
	check()
	before := j.Find(places[699])
	add(400) // the youngest records become a block
	if r, err := before(); err != nil || string(r) != want[699] {
		t.Errorf("found before, read after: %q, %v", r, err)
	}
	check()
	again()
	check()
	add(400)
	check()

	blocks := j.Blocks()()
	j.Close()
	var err error
	if j, err = Create(dir, blocks); err != nil {
		t.Fatal(err)
	}
	check()
	add(10)
	check()
	again()
	check()
	j.Close()
}
