package rules

// queue holds the pairs that have a candidate, the first of them at the head. It is a binary
// heap that knows where each pair is, so that one can be moved when its candidate changes.
type queue struct {
	heap []int32
	at   []int32 // by pair: its place in heap plus one, 0 for not there
	of   func(pair int) *candidate
}

func newQueue(pairs int, of func(int) *candidate) queue {
	return queue{heap: make([]int32, 0, pairs), at: make([]int32, pairs), of: of}
}

func (q *queue) head() (pair int, ok bool) {
	if len(q.heap) == 0 {
		return 0, false
	}
	return int(q.heap[0]), true
}

// append adds a pair out of order; order must follow.
func (q *queue) append(pair int) {
	q.heap = append(q.heap, int32(pair))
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
	switch listed := q.of(pair).advisory >= 0; {
	case i < 0 && listed:
		q.append(pair)
		q.up(len(q.heap) - 1)
	case i >= 0 && listed:
		q.down(q.up(i))
	case i >= 0:
		last := len(q.heap) - 1
		q.swap(i, last)
		q.heap, q.at[pair] = q.heap[:last], 0
		if i < last {
			q.down(q.up(i))
		}
	}
}

func (q *queue) before(i, j int) bool { return q.of(int(q.heap[i])).before(q.of(int(q.heap[j]))) }

func (q *queue) swap(i, j int) {
	q.heap[i], q.heap[j] = q.heap[j], q.heap[i]
	q.at[q.heap[i]], q.at[q.heap[j]] = int32(i+1), int32(j+1)
}

func (q *queue) up(i int) int {
	for i > 0 && q.before(i, (i-1)/2) {
		q.swap(i, (i-1)/2)
		i = (i - 1) / 2
	}
	return i
}

func (q *queue) down(i int) {
	for {
		child := 2*i + 1
		if child >= len(q.heap) {
			return
		}
		if child+1 < len(q.heap) && q.before(child+1, child) {
			child++
		}
		if !q.before(child, i) {
			return
		}
		q.swap(i, child)
		i = child
	}
}
