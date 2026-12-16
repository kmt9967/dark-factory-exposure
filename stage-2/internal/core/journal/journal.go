// Package journal keeps a sequence of records on disk, and in memory ready to be shipped. It
// does not know what a record means.
//
// The file is a signature followed by frames. A frame holds one record as it was appended, or a
// block: many records, compressed. Records are appended raw, because a record must be in the
// file before its request is answered. An imported journal arrives in blocks and is stored so.
package journal

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	fileName  = "journal"
	tempName  = "journal.new"
	signature = "exposure journal 1\n"

	frameRecord byte = 'r'
	frameBlock  byte = 'b'
	frameHead        = 1 + 4 + 4 // kind, length, checksum of kind, length and payload

	// maxPayload is far above any real frame; a longer one is damage, not data.
	maxPayload = 1 << 30

	// syncEvery bounds what a crash of the machine can lose. A crash of the process loses
	// nothing: each record has been handed to the operating system by then.
	syncEvery = time.Second
)

// errUnknownFrame is for a whole frame that a later version of the service must have written.
// Unlike damage at the end of the file, it must not be cut off.
var errUnknownFrame = errors.New("unknown kind of frame")

var checksums = crc32.MakeTable(crc32.Castagnoli)

// Journal is an open journal. Append, Find, Blocks and Close must not run at the same time.
type Journal struct {
	file  *os.File
	size  int64 // the length up to which the file is good
	frame []byte

	// All records again, the oldest first: in blocks, in blocks still being compressed, and the
	// youngest ones, which are not yet a block. What pending holds is only ever added to.
	blocks   []Block
	packing  []*packing
	unpacked int // bytes in packing
	pending  []byte
	turn     chan struct{} // held by the block that is being compressed

	unsynced atomic.Bool
	stop     chan struct{}
	stopped  sync.WaitGroup
}

// Open opens the journal in dir and replays its records, as Replay does. Without a journal in
// dir it starts an empty one. What a crash left half written at the end was never acknowledged
// and is cut off.
func Open[R any](dir string, decode func(record []byte) (R, error), apply func(R, Place) error) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// A crash during Create can leave this behind; it never took effect.
	if err := os.Remove(filepath.Join(dir, tempName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, fileName), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return Create(dir, nil)
	}
	if err != nil {
		return nil, err
	}
	j := newJournal(file)
	if err := load(j, decode, apply); err != nil {
		file.Close()
		return nil, fmt.Errorf("journal in %s: %w", dir, err)
	}
	j.startSyncing()
	return j, nil
}

func newJournal(file *os.File) *Journal {
	return &Journal{file: file, turn: make(chan struct{}, 1)}
}

// Create replaces the journal in dir by one that holds the given blocks. It happens completely
// or, when it returns an error, not at all.
func Create(dir string, blocks []Block) (*Journal, error) {
	temp := filepath.Join(dir, tempName)
	file, err := os.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	j := newJournal(file)
	j.blocks = blocks
	if err = j.writeAll(); err == nil {
		err = os.Rename(temp, filepath.Join(dir, fileName))
	}
	if err != nil {
		file.Close()
		os.Remove(temp)
		return nil, err
	}
	// From here on the new journal is the one a restart finds, so a failure may only be logged.
	if err := syncDir(dir); err != nil {
		log.Printf("journal: syncing %s: %v", dir, err)
	}
	j.startSyncing()
	return j, nil
}

func (j *Journal) writeAll() error {
	w := bufio.NewWriterSize(j.file, 1<<20)
	if _, err := w.WriteString(signature); err != nil {
		return err
	}
	j.size = int64(len(signature))
	for _, b := range j.blocks {
		j.frame = appendFrame(j.frame[:0], frameBlock, b.data)
		if _, err := w.Write(j.frame); err != nil {
			return err
		}
		j.size += int64(len(j.frame))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return j.file.Sync()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Append stores one record, given in parts that follow each other. When it returns nil, the
// record survives the end of the process. When it returns an error, the record is not part of the
// journal.
func (j *Journal) Append(parts ...[]byte) (Place, error) {
	j.frame = appendFrame(j.frame[:0], frameRecord, parts...)
	if _, err := j.file.WriteAt(j.frame, j.size); err != nil {
		// The next record overwrites what was written of this one. Cutting it off as well
		// spares a restart in between from finding it.
		if cut := j.file.Truncate(j.size); cut != nil {
			log.Printf("journal: cutting off a failed write: %v", cut)
		}
		return Place{}, err
	}
	j.size += int64(len(j.frame))
	j.unsynced.Store(true)
	return j.keep(j.frame[frameHead:]), nil
}

// keep adds a stored record to the part that is ready to be shipped.
func (j *Journal) keep(record []byte) Place {
	if j.pending == nil {
		j.pending = make([]byte, 0, max(blockSize+blockSize/4, recordHead+len(record)))
	}
	j.pending = appendRecord(j.pending, record)
	at := Place{
		block:  int32(len(j.blocks) + len(j.packing)),
		offset: int32(len(j.pending) - len(record)), length: int32(len(record)),
	}
	if len(j.pending) >= blockSize {
		j.seal()
	}
	return at
}

// Blocks returns a function that gives the whole journal as it is now. Blocks is quick; what it
// returns may have to compress, and can run at any time, also while the journal grows.
func (j *Journal) Blocks() (all func() []Block) {
	blocks := j.blocks[:len(j.blocks):len(j.blocks)]
	waiting, pending := slices.Clone(j.packing), j.pending
	return func() []Block {
		all := blocks
		for _, p := range waiting {
			all = append(all, p.wait())
		}
		if len(pending) > 0 {
			all = append(all, compress(pending))
		}
		return all
	}
}

// Close syncs and closes the file.
func (j *Journal) Close() error {
	close(j.stop)
	j.stopped.Wait()
	return errors.Join(j.file.Sync(), j.file.Close())
}

func (j *Journal) startSyncing() {
	j.stop = make(chan struct{})
	j.stopped.Add(1)
	go func() {
		defer j.stopped.Done()
		tick := time.NewTicker(syncEvery)
		defer tick.Stop()
		for {
			select {
			case <-j.stop:
				return
			case <-tick.C:
				if j.unsynced.Swap(false) {
					if err := j.file.Sync(); err != nil {
						log.Printf("journal: sync: %v", err)
					}
				}
			}
		}
	}()
}

// load reads the file from the start and leaves j ready to append.
func load[R any](j *Journal, decode func([]byte) (R, error), apply func(R, Place) error) error {
	r := bufio.NewReaderSize(j.file, 1<<20)
	head := make([]byte, len(signature))
	if _, err := io.ReadFull(r, head); err != nil || string(head) != signature {
		return errors.New("not a journal of this service")
	}
	j.size = int64(len(signature))
	var damage error // what ended the good part of the file, if not its end
	blocks, err := replay(func(yield func(part) bool) { damage = j.parts(r, yield) }, decode, apply)
	if err != nil {
		return err
	}
	j.blocks = blocks
	if errors.Is(damage, errUnknownFrame) {
		return damage
	}
	if damage != nil {
		return j.cutTail(damage)
	}
	return nil
}

// parts reads frames until the end of the file or until one is damaged, which it returns.
func (j *Journal) parts(r io.Reader, yield func(part) bool) (damage error) {
	var content []byte // records that were appended one by one, and wait to become a block
	seal := func() {
		if len(content) > 0 {
			yield(part{content: content})
			content = nil
		}
	}
	for {
		kind, payload, err := j.readFrame(r)
		if err != nil {
			seal()
			if err == io.EOF {
				return nil
			}
			return err
		}
		if kind == frameBlock {
			seal()
			yield(part{block: newBlock(bytes.Clone(payload))})
		} else {
			if content == nil {
				content = make([]byte, 0, blockSize+blockSize/4)
			}
			if content = appendRecord(content, payload); len(content) >= blockSize {
				seal()
			}
		}
		j.size += int64(frameHead + len(payload))
	}
}

// readFrame returns io.EOF exactly at the end of the file. The payload is valid until the next
// call.
func (j *Journal) readFrame(r io.Reader) (byte, []byte, error) {
	var head [frameHead]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	length := binary.LittleEndian.Uint32(head[1:])
	if length > maxPayload {
		return 0, nil, errors.New("impossible length")
	}
	if uint32(cap(j.frame)) < length {
		j.frame = make([]byte, length)
	}
	payload := j.frame[:length]
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, io.ErrUnexpectedEOF
	}
	if frameSum(head[:5], payload) != binary.LittleEndian.Uint32(head[5:]) {
		return 0, nil, errors.New("wrong checksum")
	}
	if head[0] != frameRecord && head[0] != frameBlock {
		return 0, nil, fmt.Errorf("%w %q", errUnknownFrame, head[0])
	}
	return head[0], payload, nil
}

// cutTail drops what follows the last good frame.
func (j *Journal) cutTail(reason error) error {
	info, err := j.file.Stat()
	if err != nil {
		return err
	}
	log.Printf("journal: dropping the last %d bytes, left by an interrupted write: %v",
		info.Size()-j.size, reason)
	return j.file.Truncate(j.size)
}

// appendFrame adds a frame whose payload is the parts, one after the other.
func appendFrame(to []byte, kind byte, parts ...[]byte) []byte {
	start, length := len(to), 0
	for _, p := range parts {
		length += len(p)
	}
	to = slices.Grow(to, frameHead+length)
	to = append(to, kind)
	to = binary.LittleEndian.AppendUint32(to, uint32(length))
	to = append(to, 0, 0, 0, 0) // the checksum, once the payload is there
	for _, p := range parts {
		to = append(to, p...)
	}
	frame := to[start:]
	binary.LittleEndian.PutUint32(frame[5:], frameSum(frame[:5], frame[frameHead:]))
	return to
}

func frameSum(head, payload []byte) uint32 {
	return crc32.Update(crc32.Checksum(head, checksums), checksums, payload)
}
