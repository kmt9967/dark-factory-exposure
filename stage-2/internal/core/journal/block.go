package journal

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// blockSize is how many bytes of records make a block: enough to compress well, and little
// enough that compressing one never holds up a request noticeably.
const blockSize = 256 << 10

var errBlock = errors.New("damaged block")

// Block is a run of compressed records. It never changes.
type Block struct {
	data []byte
	sum  [sha256.Size]byte
}

func newBlock(data []byte) Block { return Block{data: data, sum: sha256.Sum256(data)} }

// appendRecord adds a record to the uncompressed content of a block: its length, then itself.
func appendRecord(to, record []byte) []byte {
	to = binary.LittleEndian.AppendUint32(to, uint32(len(record)))
	return append(to, record...)
}

func compress(content []byte) Block {
	var out bytes.Buffer
	w, err := flate.NewWriter(&out, flate.BestSpeed)
	if err == nil {
		_, err = w.Write(content)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		panic(err) // the level is valid and a buffer takes every write
	}
	return newBlock(bytes.Clone(out.Bytes()))
}

// Records passes every record of the block to each, in order.
func (b Block) Records(each func(record []byte) error) error {
	content, err := b.content()
	if err != nil {
		return err
	}
	return eachRecord(content, each)
}

// content unpacks the block.
func (b Block) content() ([]byte, error) {
	var all bytes.Buffer
	all.Grow(blockSize + blockSize/4) // enough for most blocks
	if _, err := all.ReadFrom(flate.NewReader(bytes.NewReader(b.data))); err != nil {
		return nil, errBlock
	}
	return all.Bytes(), nil
}

func eachRecord(content []byte, each func(record []byte) error) error {
	for len(content) > 0 {
		if len(content) < 4 {
			return errBlock
		}
		length := uint64(binary.LittleEndian.Uint32(content))
		content = content[4:]
		if uint64(len(content)) < length {
			return errBlock
		}
		if err := each(content[:length:length]); err != nil {
			return err
		}
		content = content[length:]
	}
	return nil
}

// BlocksOf makes a journal's blocks from records.
func BlocksOf(records ...[]byte) []Block {
	var content []byte
	for _, r := range records {
		content = appendRecord(content, r)
	}
	return []Block{compress(content)}
}
