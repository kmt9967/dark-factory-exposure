package journal

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// A document is a journal as one JSON object. The blocks are base64 text, so the document
// survives a client that parses it and writes it again, and the checksum covers everything, so
// any other change to it is noticed.
const (
	documentFormat  = "exposure-journal"
	documentVersion = 1
)

type document struct {
	Format   string   `json:"format"`
	Version  int      `json:"version"`
	Checksum string   `json:"checksum"`
	Blocks   [][]byte `json:"blocks"`
}

// EncodeDocument writes blocks as a document.
func EncodeDocument(blocks []Block) []byte {
	head := fmt.Sprintf(`{"format":%q,"version":%d,"checksum":%q,"blocks":[`,
		documentFormat, documentVersion, documentSum(blocks))
	size := len(head) + 2
	for _, b := range blocks {
		size += base64.StdEncoding.EncodedLen(len(b.data)) + 3
	}
	// Written by hand because encoding/json would copy tens of megabytes several times.
	doc := append(make([]byte, 0, size), head...)
	for i, b := range blocks {
		if i > 0 {
			doc = append(doc, ',')
		}
		doc = append(doc, '"')
		doc = base64.StdEncoding.AppendEncode(doc, b.data)
		doc = append(doc, '"')
	}
	return append(doc, "]}"...)
}

// DecodeDocument reads a document that EncodeDocument wrote, and refuses any other.
func DecodeDocument(doc []byte) ([]Block, error) {
	d := json.NewDecoder(bytes.NewReader(doc))
	d.DisallowUnknownFields()
	var in document
	if err := d.Decode(&in); err != nil {
		return nil, fmt.Errorf("not an exported document: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("not an exported document: more than one JSON value")
	}
	if in.Format != documentFormat || in.Version != documentVersion || in.Blocks == nil {
		return nil, errors.New("not an exported document of this service")
	}
	blocks := make([]Block, len(in.Blocks))
	for i, data := range in.Blocks {
		blocks[i] = newBlock(data)
	}
	if documentSum(blocks) != in.Checksum {
		return nil, errors.New("the document was changed after its export")
	}
	return blocks, nil
}

// documentSum is a checksum over the format, the version and, through their own checksums, the
// blocks and their order.
func documentSum(blocks []Block) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s %d\n", documentFormat, documentVersion)
	for _, b := range blocks {
		h.Write(b.sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}
