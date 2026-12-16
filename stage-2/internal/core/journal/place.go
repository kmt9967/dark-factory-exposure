package journal

// Place is where a record, or the end of one, is found again in the journal. It stays right
// while the journal grows, over a restart, and in a journal made from this one's blocks.
type Place struct{ block, offset, length int32 }

// Tail is the place of the last n bytes.
func (p Place) Tail(n int) Place {
	p.offset += p.length - int32(n)
	p.length = int32(n)
	return p
}

// Find returns a function that reads what is at the place. Finding is quick, and must not run
// at the same time as Append; reading may have to unpack a block, and can run at any time.
func (j *Journal) Find(p Place) (read func() ([]byte, error)) {
	if int(p.block) == len(j.blocks) { // among the youngest records
		found := append([]byte(nil), j.pending[p.offset:p.offset+p.length]...)
		return func() ([]byte, error) { return found, nil }
	}
	b := j.blocks[p.block]
	return func() ([]byte, error) {
		content, err := b.content()
		if err != nil || int(p.offset)+int(p.length) > len(content) {
			return nil, errBlock
		}
		return append([]byte(nil), content[p.offset:p.offset+p.length]...), nil
	}
}
