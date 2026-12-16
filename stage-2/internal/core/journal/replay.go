package journal

import (
	"iter"
	"runtime"
)

// Replay passes every record of the blocks to apply, in order, as decode reads it. Unpacking and
// decoding is nearly all of the work, so that is done for several blocks at the same time:
// decode is called concurrently. A record given to decode stays valid for as long as it is used.
func Replay[R any](blocks []Block, decode func(record []byte) (R, error), apply func(R) error) error {
	_, err := replay(func(yield func(part) bool) {
		for _, b := range blocks {
			if !yield(part{block: b}) {
				return
			}
		}
	}, decode, apply)
	return err
}

// part is a stretch of a journal: a block, or the records that are to become one.
type part struct {
	block   Block
	content []byte // nil for a block
}

// replay returns the parts as blocks, besides doing what Replay does. After an error it still
// goes through all parts, so that parts has always run to its end when replay returns.
func replay[R any](parts iter.Seq[part], decode func([]byte) (R, error), apply func(R) error) ([]Block, error) {
	type outcome struct {
		block   Block
		records []R
		err     error
	}
	prepare := func(p part) (o outcome) {
		content := p.content
		if content != nil {
			o.block = compress(content)
		} else {
			o.block = p.block
			if content, o.err = p.block.content(); o.err != nil {
				return o
			}
		}
		o.err = eachRecord(content, func(record []byte) error {
			r, err := decode(record)
			o.records = append(o.records, r)
			return err
		})
		return o
	}

	// The queue keeps the order, and its length limits how many parts are in memory at once.
	queue := make(chan chan outcome, runtime.GOMAXPROCS(0))
	go func() {
		defer close(queue)
		for p := range parts {
			result := make(chan outcome, 1)
			queue <- result
			go func() { result <- prepare(p) }()
		}
	}()
	var blocks []Block
	var failed error
	for result := range queue {
		o := <-result
		if failed != nil {
			continue
		}
		failed = o.err
		blocks = append(blocks, o.block)
		for i := 0; i < len(o.records) && failed == nil; i++ {
			failed = apply(o.records[i])
		}
	}
	return blocks, failed
}
