package rules

// queue holds the pairs that have a candidate, the first of them at the head. It is a binary
// heap that knows where each pair is, so that one can be moved when its candidate changes. The
// heap holds a copy of each candidate's order, which settles nearly every comparison.
type queue struct {
	heap []entry
	at   []int32 // by pair: its place in heap plus one, 0 for not there
	of   func(pair int) *candidate
}

type entry struct {
	order uint64
	pair  int32
}

func newQueue(pairs int, of func(int) *candidate) queue {
	return queue{heap: make([]entry, 0, pairs), at: make([]int32, pairs), of: of}
}

func (q *queue) head() (pair int, ok bool) {
	if len(q.heap) == 0 {
		return 0, false
	}
	return int(q.heap[0].pair), true
}

// append adds a pair out of order; order must follow.
func (q *queue) append(pair int) {
	q.heap = append(q.heap, entry{q.of(pair).order, int32(pair)})
	q.at[pair] = int32(len(q.heap))
}

func (q *queue) order() {
	for i := len(q.heap)/2 - 1; i >= 0; i-- {
		q.down(i)
	}
}

// fix puts the pair where its candidate, as it is now, belongs.
func (q *queue) fix(pair int) {
	i := int(q.at[pair]) - 1
	switch c := q.of(pair); {
	case i < 0 && c.advisory >= 0:
		q.append(pair)
		q.up(len(q.heap) - 1)
	case c.advisory >= 0:
		q.heap[i].order = c.order
		q.down(q.up(i))
	case i >= 0:
		last := len(q.heap) - 1
		q.at[pair] = 0
		moved := q.heap[last]
		q.heap = q.heap[:last]
		if i < last {
			q.heap[i], q.at[moved.pair] = moved, int32(i+1)
			q.down(q.up(i))
		}
	}
}

func (q *queue) before(a, b entry) bool {
	if a.order != b.order {
		return a.order < b.order
	}
	return q.of(int(a.pair)).id < q.of(int(b.pair)).id
}

// up and down move the entry at i to its place and return that.
func (q *queue) up(i int) int {
	e := q.heap[i]
	for i > 0 {
		parent := (i - 1) / 2
		if !q.before(e, q.heap[parent]) {
			break
		}
		q.heap[i], q.at[q.heap[parent].pair] = q.heap[parent], int32(i+1)
		i = parent
	}
	q.heap[i], q.at[e.pair] = e, int32(i+1)
	return i
}

func (q *queue) down(i int) int {
	e := q.heap[i]
	for {
		child := 2*i + 1
		if child >= len(q.heap) {
			break
		}
		if child+1 < len(q.heap) && q.before(q.heap[child+1], q.heap[child]) {
			child++
		}
		if !q.before(q.heap[child], e) {
			break
		}
		q.heap[i], q.at[q.heap[child].pair] = q.heap[child], int32(i+1)
		i = child
	}
	q.heap[i], q.at[e.pair] = e, int32(i+1)
	return i
}
