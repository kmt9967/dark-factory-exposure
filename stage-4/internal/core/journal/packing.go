package journal

// maxUnpacked is how many bytes of finished blocks may wait for their compression. A caller of
// Append that would go over it waits for the oldest one, so a long burst of large records costs
// time and not memory.
const maxUnpacked = 32 << 20

// packing is a finished block on its way to be compressed. That takes longer than everything
// else Append does, and nobody has to wait for it: the records are in the file already.
type packing struct {
	content []byte        // never changes
	done    chan struct{} // closed when block is set
	block   Block
}

// startPacking compresses content in the background. turn lets one block at a time have a CPU,
// so that the requests keep the others.
func startPacking(content []byte, turn chan struct{}) *packing {
	p := &packing{content: content, done: make(chan struct{})}
	go func() {
		turn <- struct{}{}
		p.block = compress(content)
		<-turn
		close(p.done)
	}()
	return p
}

// wait returns the compressed block. Any number of callers may wait at the same time.
func (p *packing) wait() Block {
	<-p.done
	return p.block
}

// seal makes a block of the pending records.
func (j *Journal) seal() {
	j.packing = append(j.packing, startPacking(j.pending, j.turn))
	j.unpacked += len(j.pending)
	j.pending = nil // not reused: the block, Find and Blocks still read it
	for len(j.packing) > 0 && (j.unpacked > maxUnpacked || j.packing[0].isDone()) {
		j.unpacked -= len(j.packing[0].content)
		j.blocks = append(j.blocks, j.packing[0].wait())
		j.packing[0] = nil // lets go of the content
		j.packing = j.packing[1:]
	}
}

func (p *packing) isDone() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}
