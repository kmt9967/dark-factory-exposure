package core

import (
	"encoding/binary"
	"errors"
	"slices"
)

// pieces is a text made of parts that mostly come more than once. The answer to a plan is
// stored so: as a whole it can be 2 MB, of which all but a tenth repeats, and 50 of those at
// once are more than a disk takes without making everybody wait.
type pieces struct {
	parts [][]byte
	order []int // the text is these parts, one after the other
}

// part makes a part known and returns its number for order.
func (p *pieces) part(text []byte) int {
	p.parts = append(p.parts, text)
	return len(p.parts) - 1
}

// join returns the text.
func (p *pieces) join() []byte {
	size := 0
	for _, i := range p.order {
		size += len(p.parts[i])
	}
	text := make([]byte, 0, size)
	for _, i := range p.order {
		text = append(text, p.parts[i]...)
	}
	return text
}

// pack returns the stored form: how many parts there are, each with its length in front, and
// then the order. All numbers are varints.
func (p *pieces) pack() []byte {
	size := binary.MaxVarintLen64 + 3*len(p.order) // a guess, and nearly always enough
	for _, part := range p.parts {
		size += 2 + len(part)
	}
	out := binary.AppendUvarint(make([]byte, 0, size), uint64(len(p.parts)))
	for _, part := range p.parts {
		out = binary.AppendUvarint(out, uint64(len(part)))
		out = append(out, part...)
	}
	for _, i := range p.order {
		out = binary.AppendUvarint(out, uint64(i))
	}
	return out
}

var errPieces = errors.New("damaged pieces of an answer")

// unpack reads the stored form back. The parts share memory with data.
func unpack(data []byte) (*pieces, error) {
	damaged := false
	number := func(below int) int {
		n, width := binary.Uvarint(data)
		if width <= 0 || n >= uint64(below) {
			damaged = true
			return 0
		}
		data = data[width:]
		return int(n)
	}
	p := &pieces{}
	for count := number(len(data) + 1); len(p.parts) < count && !damaged; {
		length := number(len(data) + 1)
		if length > len(data) {
			return nil, errPieces
		}
		p.part(slices.Clip(data[:length]))
		data = data[length:]
	}
	for len(data) > 0 && !damaged {
		p.order = append(p.order, number(len(p.parts)))
	}
	if damaged {
		return nil, errPieces
	}
	return p, nil
}
