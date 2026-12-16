package planner

import (
	"container/heap"
	"slices"
)

// bundle is the releases of shared packages that a set still needs a slot for, in order and
// filled up with zeros: package times newestTargets, plus the target, plus 1.
type bundle [mostMoves]int32

func (b *bundle) size() int {
	n := 0
	for n < len(b) && b[n] != 0 {
		n++
	}
	return n
}

// with and without return the bundle after one release joined or left it.
func (b bundle) with(release int32) bundle {
	for i, r := range b {
		if r == release {
			return b
		}
		if r == 0 || r > release {
			copy(b[i+1:], b[i:])
			b[i] = release
			return b
		}
	}
	return b
}

func (b bundle) without(release int32) bundle {
	for i, r := range b {
		if r == release {
			copy(b[i:], b[i+1:])
			b[len(b)-1] = 0
		}
	}
	return b
}

// offer is something slots can be spent on: one set on packages that do not share slots, or a
// bundle of releases for every deployment that gains by it.
type offer struct {
	value  float64 // for each slot
	order  int     // the order in which offers were made: it settles ties
	set    int32   // -1 for a bundle
	bundle bundle
}

type offers []offer

func (o offers) Len() int { return len(o) }
func (o offers) Less(i, j int) bool {
	if o[i].value != o[j].value {
		return o[i].value > o[j].value
	}
	return o[i].order < o[j].order
}
func (o offers) Swap(i, j int) { o[i], o[j] = o[j], o[i] }
func (o *offers) Push(x any)   { *o = append(*o, x.(offer)) }
func (o *offers) Pop() any {
	last := len(*o) - 1
	x := (*o)[last]
	*o = (*o)[:last]
	return x
}

// market spends the slots of a plan.
type market struct {
	search
	left    int // free slots
	hosts   []*host
	sets    []set
	open    []bool             // by release of a bundle: it has a slot
	needing [][]int32          // by release of a bundle: the sets that need it
	bundles map[bundle][]int32 // the sets that need exactly these
	offers  offers
	made    int
	best    []int32 // by host: the best set of the bundle being valued, -1 for none
	last    float64 // what the last slot was worth
}

// spend gives the slots away one offer at a time, each time on the one that adds the most for each
// slot it takes.
func spend(in *Input, packages []judged) *market {
	m := &market{search: search{in: in, packages: packages}, left: in.Slots,
		hosts: newHosts(in, packages), open: make([]bool, len(packages)*newestTargets+1),
		needing: make([][]int32, len(packages)*newestTargets+1), bundles: map[bundle][]int32{},
		best: make([]int32, len(in.Deployments))}
	for d := range m.best {
		m.best[d] = -1
	}
	m.offerAll(m.lookAtAll())
	for m.left > 0 && len(m.offers) > 0 {
		o := heap.Pop(&m.offers).(offer)
		if o.set >= 0 {
			if s := &m.sets[o.set]; !s.dead && s.slots <= m.left {
				m.left -= s.slots
				m.last = o.value
				m.offerAll(m.take(int(o.set), nil))
			}
			continue
		}
		value := m.worth(o.bundle)
		if value <= 0 || o.bundle.size() > m.left {
			m.clear(o.bundle)
			continue
		}
		if value < o.value && len(m.offers) > 0 && value < m.offers[0].value {
			m.clear(o.bundle)
			o.value = value
			heap.Push(&m.offers, o)
			continue
		}
		m.last = value
		m.buy(o.bundle)
	}
	if m.left > 0 {
		m.last = 0
	}
	return m
}

// lookAtAll lists the sets of every host. Half of the steps are for this, and each host gets its
// share of those still left, so that the last one is not worse off than the first.
func (m *market) lookAtAll() (touched []bundle) {
	waiting := 0
	for _, h := range m.hosts {
		if h != nil {
			waiting++
		}
	}
	steps := searchSteps / 2
	for d, h := range m.hosts {
		if h == nil {
			continue
		}
		share := steps / waiting
		m.total = share
		for part := range h.running {
			touched = m.look(d, int32(part), touched)
		}
		steps -= share - m.total
		waiting--
	}
	m.total = searchSteps/2 + steps
	return touched
}

// look lists the sets of one part of a host. It adds the bundles they need to touched.
func (m *market) look(d int, part int32, touched []bundle) []bundle {
	h := m.hosts[d]
	for _, changes := range m.around(h, part) {
		s := set{host: d, changes: changes}
		for _, c := range changes {
			s.value += m.gain(c)
			p := h.running[c.running].Package
			if !m.in.Packages[p].Shared {
				if h.taken[c.running] < 0 {
					s.slots++
				}
			} else if release := int32(p*newestTargets + c.target + 1); !m.open[release] {
				s.missing = s.missing.with(release)
			}
		}
		i := int32(len(m.sets))
		m.sets = append(m.sets, s)
		h.sets[part] = append(h.sets[part], i)
		switch size := s.missing.size(); {
		case size > 0:
			for _, release := range s.missing[:size] {
				m.needing[release] = append(m.needing[release], i)
			}
			m.bundles[s.missing] = append(m.bundles[s.missing], i)
			touched = append(touched, s.missing)
		case s.slots > 0:
			m.offer(offer{value: s.value / float64(s.slots), set: i})
		}
	}
	return touched
}

func (m *market) offer(o offer) {
	o.order = m.made
	m.made++
	heap.Push(&m.offers, o)
}

func (m *market) offerAll(touched []bundle) {
	slices.SortFunc(touched, func(a, b bundle) int { return slices.Compare(a[:], b[:]) })
	for _, b := range slices.Compact(touched) {
		if value := m.worth(b); value > 0 {
			m.offer(offer{value: value, set: -1, bundle: b})
		}
		m.clear(b)
	}
}

// each visits the sets in play that need nothing but releases of the bundle.
func (m *market) each(b bundle, do func(i int32)) {
	n := b.size()
	for some := 1; some < 1<<n; some++ {
		var part bundle
		k := 0
		for i := range n {
			if some>>i&1 == 1 {
				part[k] = b[i]
				k++
			}
		}
		for _, i := range m.bundles[part] {
			if s := &m.sets[i]; !s.dead && s.missing == part {
				do(i)
			}
		}
	}
}

// worth is what the bundle adds for each of its slots when every deployment takes its best set.
// It leaves those sets in best, for buy or clear.
func (m *market) worth(b bundle) float64 {
	sum := 0.0
	m.each(b, func(i int32) {
		s := &m.sets[i]
		if before := m.best[s.host]; before < 0 {
			m.best[s.host] = i
			sum += s.value
		} else if s.value > m.sets[before].value {
			sum += s.value - m.sets[before].value
			m.best[s.host] = i
		}
	})
	return sum / float64(b.size())
}

func (m *market) clear(b bundle) {
	m.each(b, func(i int32) { m.best[m.sets[i].host] = -1 })
}

// buy gives the bundle its slots and lets every deployment take its best set.
func (m *market) buy(b bundle) {
	var takers []int32
	for d, i := range m.best {
		if i >= 0 {
			takers = append(takers, i)
			m.best[d] = -1
		}
	}
	m.left -= b.size()
	var touched []bundle
	var joins []int32
	for _, release := range b[:b.size()] {
		m.open[release] = true
		for _, i := range m.needing[release] {
			s := &m.sets[i]
			if s.dead {
				continue
			}
			s.missing = s.missing.without(release)
			if s.missing.size() == 0 {
				joins = append(joins, i)
			} else {
				m.bundles[s.missing] = append(m.bundles[s.missing], i)
				touched = append(touched, s.missing)
			}
		}
	}
	for _, i := range takers {
		touched = m.take(int(i), touched)
	}
	for _, i := range joins {
		if s := &m.sets[i]; !s.dead {
			touched = m.join(s.host, m.hosts[s.host].part[s.changes[0].running], touched)
		}
	}
	m.offerAll(touched)
}

// take puts a set on the plan, and then what else its part of the host gains for no slot.
func (m *market) take(i int, touched []bundle) []bundle {
	s := m.sets[i]
	h := m.hosts[s.host]
	for _, c := range s.changes {
		h.taken[c.running] = c.target
		h.at[c.running] = m.packages[h.running[c.running].Package].future.targets[c.target]
	}
	part := h.part[s.changes[0].running]
	for _, j := range h.sets[part] {
		m.sets[j].dead = true
	}
	h.sets[part] = h.sets[part][:0]
	return m.join(s.host, part, m.look(s.host, part, touched))
}

// join takes the best set of the part that needs no slot, if there is one.
func (m *market) join(d int, part int32, touched []bundle) []bundle {
	best := int32(-1)
	for _, i := range m.hosts[d].sets[part] {
		if s := &m.sets[i]; s.slots == 0 && s.missing.size() == 0 && (best < 0 || s.value > m.sets[best].value) {
			best = i
		}
	}
	if best < 0 {
		return touched
	}
	return m.take(int(best), touched)
}

// upgrades returns the plan.
func (m *market) upgrades() []Upgrade {
	plan := []Upgrade{}
	for d, h := range m.hosts {
		if h == nil {
			continue
		}
		for r, t := range h.taken {
			if t >= 0 {
				plan = append(plan, Upgrade{Deployment: d, Package: h.running[r].Package, Release: h.at[r]})
			}
		}
	}
	return plan
}
