package rules

import (
	"math"
	"math/bits"
	"slices"
)

// Starting is the starting policy: the open exposures that are not accepted, by weight, each
// closed by the oldest release that closes it and that rule 3 allows to add by itself. A walk
// goes to the end of the list, and the list is walked again when the walk added something. When
// a walk adds nothing, one set of upgrades with the fewest members is added for the first
// exposure that has one.
func Starting(in *Input) []Upgrade {
	d := NewDraft(in)
	newWalk(d).run()
	return d.upgrades
}

// walk goes through the exposures for the policy. It does not read the list from the top on
// every walk: it keeps, for every pair of a deployment and a package, the next exposure the
// policy could act on, in a queue, and looks again only at what an addition can have changed.
type walk struct {
	d     *Draft
	pairs []pair
	first []int // by deployment: where its pairs begin, and one more for the end

	single queue
	set    queue
	stale  []bool // by deployment: its pairs' sets are to be looked for again
	dirty  []int  // the deployments marked stale
	refuse []int  // the pairs that have refusals
	mask   []uint64

	cursor candidate // where the walk has got to: the exposure it last closed
	later  []int     // pairs with something to close above the cursor, for the next walk
}

// pair is a package that a deployment open today runs.
type pair struct {
	deployment  int
	running     *Running
	top         int32 // the index into Open of its heaviest exposure, or -1
	single, set candidate
	ideal       bool // single is the best the pair could ever be offered
	waiting     bool // the pair is on the walk's later list
	refused     []refusal
	barren      refusal // set when no set closes any of its exposures
}

// candidate is an exposure the policy can act on, or none when advisory is -1.
type candidate struct {
	order    uint64 // the heaviest first, then by deployment
	id       string // then by advisory
	advisory int
	release  int // for a single upgrade
}

// refusal is an exposure that no set closes, as things are.
type refusal struct {
	advisory int
	held     bool // for barren: there is a refusal
	forSlots bool // a release taken for another deployment may change that
}

var none = candidate{advisory: -1}

func (a *candidate) before(b *candidate) bool {
	return a.order < b.order || a.order == b.order && a.id < b.id
}

func (w *walk) offer(p *pair, o *Open) candidate {
	in := w.d.m.in
	a := &in.Packages[p.running.Package].Advisories[o.Advisory]
	weight := Weight(in.Deployments[p.deployment].Criticality, a, o.FixBy, in.Day)
	return candidate{uint64(math.MaxUint32-weight)<<32 | uint64(p.deployment), a.ID, o.Advisory, 0}
}

func newWalk(d *Draft) *walk {
	in := d.m.in
	total := 0
	for i := range in.Deployments {
		if d.m.open[i] {
			total += len(in.Deployments[i].Running)
		}
	}
	w := &walk{d: d, pairs: make([]pair, 0, total), first: make([]int, len(in.Deployments)+1),
		stale: make([]bool, len(in.Deployments))}
	for i := range in.Deployments {
		w.first[i] = len(w.pairs)
		if !d.m.open[i] {
			continue
		}
		for j := range in.Deployments[i].Running {
			w.pairs = append(w.pairs, pair{deployment: i, running: &in.Deployments[i].Running[j],
				top: -1, single: none, set: none})
		}
		w.mark(i)
	}
	w.first[len(in.Deployments)] = len(w.pairs)
	w.single = newQueue(len(w.pairs), func(i int) *candidate { return &w.pairs[i].single })
	w.set = newQueue(len(w.pairs), func(i int) *candidate { return &w.pairs[i].set })
	movable := w.movableAtStart()
	for i := range w.pairs {
		p := &w.pairs[i]
		if d.planned[p.deployment*len(in.Packages)+p.running.Package] != 0 {
			continue
		}
		advisories := in.Packages[p.running.Package].Advisories
		criticality, heaviest := in.Deployments[p.deployment].Criticality, int64(-1)
		for k := range p.running.Open {
			o := &p.running.Open[k]
			if o.AcceptedOn(in.Day) {
				continue
			}
			a := &advisories[o.Advisory]
			weight := Weight(criticality, a, o.FixBy, in.Day)
			if weight > heaviest || weight == heaviest && a.ID < advisories[p.running.Open[p.top].Advisory].ID {
				p.top, heaviest = int32(k), weight
			}
		}
		if w.choose(i, movable(i)); p.single.advisory >= 0 {
			w.single.append(i)
		}
	}
	w.single.order()
	return w
}

func (w *walk) mark(deployment int) {
	if !w.stale[deployment] {
		w.stale[deployment] = true
		w.dirty = append(w.dirty, deployment)
	}
}

// run carries the policy to its end.
func (w *walk) run() {
	var one [1]Upgrade
	for {
		if u, ok := w.nextSingle(); ok {
			one[0] = u
			w.add(one[:])
		} else if w.walkAgain() {
			continue
		} else if set := w.nextSet(); set != nil {
			w.cursor = candidate{} // a set is followed by a walk from the top
			w.add(set)
		} else {
			return
		}
	}
}

// walkAgain starts the next walk, at the end of one, and tells whether it has anything to do.
// Every other pair is as it was when the last walk passed it, with nothing to close.
func (w *walk) walkAgain() bool {
	w.cursor = candidate{}
	for _, i := range w.later {
		w.pairs[i].waiting = false
		w.again(i)
	}
	w.later = w.later[:0]
	_, ok := w.single.head()
	return ok
}

// passed tells whether this walk is beyond the candidate already, and then keeps the pair for
// the next one.
func (w *walk) passed(i int, c *candidate) bool {
	if w.cursor.before(c) {
		return false
	}
	if p := &w.pairs[i]; !p.waiting {
		p.waiting = true
		w.later = append(w.later, i)
	}
	return true
}

// add puts the set on the plan and looks again at what that can have changed: the packages of
// its deployment that are linked to those upgraded, and everything once the last slot is taken.
func (w *walk) add(set []Upgrade) {
	d := w.d
	wasFull, taken := d.Free() <= 0, false
	for _, u := range set {
		taken = taken || d.m.in.Packages[u.Package].Shared && d.price(u.Package, u.Release) != 0
	}
	d.Add(set)
	deployment := set[0].Deployment
	from, to := w.first[deployment], w.first[deployment+1]
	for _, u := range set {
		i := from + int(d.m.pos[deployment*len(d.m.in.Packages)+u.Package]) - 1
		w.pairs[i].single, w.pairs[i].set = none, none
		w.single.fix(i)
		w.set.fix(i)
	}
	if !wasFull && d.Free() <= 0 {
		for i := range w.pairs {
			p := &w.pairs[i]
			p.refused, p.barren = nil, refusal{}
			if p.single.advisory >= 0 {
				w.again(i)
			}
		}
		// A pair with no single upgrade has none with fewer releases to move to either.
		for i := from; i < to; i++ {
			w.again(i)
		}
		for k := range d.m.in.Deployments {
			w.mark(k)
		}
		w.refuse = w.refuse[:0]
		return
	}
	for _, u := range set {
		for _, q := range d.m.links[u.Package] {
			if i := d.m.pos[deployment*len(d.m.in.Packages)+q]; i != 0 {
				w.recheck(from+int(i)-1, u)
			}
		}
	}
	if len(w.refuse) > 0 {
		for i := from; i < to; i++ {
			w.pairs[i].refused, w.pairs[i].barren = nil, refusal{}
		}
	}
	w.mark(deployment)
	if !taken {
		return
	}
	// A release that others can now join may bring a set within the slots that are left.
	for _, i := range w.refuse {
		p := &w.pairs[i]
		changed := p.barren.forSlots
		if changed {
			p.barren = refusal{}
		}
		p.refused = slices.DeleteFunc(p.refused, func(r refusal) bool {
			changed = changed || r.forSlots
			return r.forSlots
		})
		if changed {
			w.mark(p.deployment)
		}
	}
}

// recheck looks at a pair again after u upgraded a package linked to it. The best a pair can be
// offered stays so as long as the two releases still go together.
func (w *walk) recheck(i int, u Upgrade) {
	p := &w.pairs[i]
	if p.ideal && p.single.advisory >= 0 {
		m, pkg, release := w.d.m, p.running.Package, p.single.release
		asks, asked := m.requires(pkg, u.Package), m.requires(u.Package, pkg)
		if (asks == nil || asks.accepts(release, u.Release)) && (asked == nil || asked.accepts(u.Release, release)) {
			return
		}
	}
	w.again(i)
}

func (w *walk) again(i int) {
	w.look(i)
	w.single.fix(i)
}

// nextSingle is the upgrade the walk adds next, when some exposure can be closed by one.
func (w *walk) nextSingle() (Upgrade, bool) {
	i, ok := w.single.head()
	if !ok {
		return Upgrade{}, false
	}
	p := &w.pairs[i]
	w.cursor = p.single
	return Upgrade{p.deployment, p.running.Package, p.single.release}, true
}

// movable returns the releases that one upgrade of the pair's package may move to.
func (w *walk) movable(deployment int, running *Running) []uint64 {
	d, m := w.d, w.d.m
	pkg := running.Package
	w.mask = append(w.mask[:0], m.fit[pkg]...)
	mask := w.mask
	for k := range m.needs[pkg] {
		nd := &m.needs[pkg][k]
		and(mask, m.met(pkg, nd, d.at(deployment, nd.pkg)))
	}
	// What the others require of the package bounds the releases it can move to.
	from, to := running.Release+1, len(m.in.Packages[pkg].Releases)
	for _, h := range m.links[pkg] {
		if nd := m.requires(h, pkg); nd != nil {
			if release := d.at(deployment, h); release >= 0 {
				from, to = max(from, int(nd.from[release])), min(to, int(nd.to[release]))
			}
		}
	}
	trim(mask, from, to)
	if d.Free() <= 0 {
		if t := d.taken[pkg]; t != nil {
			and(mask, t)
		} else {
			clear(mask)
		}
	}
	return mask
}

// movableAtStart works movable out once for deployments that run the same, and returns it by
// pair. It holds for the plan as it is when called.
func (w *walk) movableAtStart() func(pair int) []uint64 {
	d := w.d
	groups := map[string][][]uint64{}
	byDeployment := make([][][]uint64, len(d.m.in.Deployments))
	var key []byte
	for deployment := range byDeployment {
		if w.first[deployment] == w.first[deployment+1] {
			continue
		}
		key = d.signature(deployment, key[:0])
		masks, ok := groups[string(key)]
		if !ok {
			running := d.m.in.Deployments[deployment].Running
			masks = make([][]uint64, len(running))
			for i := range running {
				masks[i] = slices.Clone(w.movable(deployment, &running[i]))
			}
			groups[string(key)] = masks
		}
		byDeployment[deployment] = masks
	}
	return func(i int) []uint64 {
		deployment := w.pairs[i].deployment
		return byDeployment[deployment][i-w.first[deployment]]
	}
}

// look finds the heaviest exposure of the pair, of those the walk has not passed, that one
// upgrade closes, and the oldest release that does.
func (w *walk) look(i int) {
	p := &w.pairs[i]
	if p.top < 0 || w.d.planned[p.deployment*len(w.d.m.in.Packages)+p.running.Package] != 0 {
		p.single, p.ideal = none, false
		return
	}
	w.choose(i, w.movable(p.deployment, p.running))
}

// choose is look with the releases the pair may move to at hand.
func (w *walk) choose(i int, mask []uint64) {
	p := &w.pairs[i]
	m := w.d.m
	pkg := p.running.Package
	p.single, p.ideal = none, false
	if p.top < 0 {
		return
	}
	top := &p.running.Open[p.top]
	closing := m.closing(pkg, top.Advisory)
	if release := first(mask, closing); release >= 0 {
		if c := w.offer(p, top); !w.passed(i, &c) {
			c.release = release
			p.single = c
			// The oldest there is: whatever else becomes possible will not be preferred.
			p.ideal = release == w.oldest(pkg, closing, p.running.Release+1)
			return
		}
	}
	for k := range p.running.Open {
		o := &p.running.Open[k]
		if o.AcceptedOn(m.in.Day) {
			continue
		}
		release := first(mask, m.closing(pkg, o.Advisory))
		if release < 0 {
			continue
		}
		if c := w.offer(p, o); !w.passed(i, &c) && (p.single.advisory < 0 || c.before(&p.single)) {
			c.release = release
			p.single = c
		}
	}
}

// oldest is the oldest release from from on that closes and that some plan could move to.
func (w *walk) oldest(pkg int, closing []uint64, from int) int {
	fit := w.d.m.fit[pkg]
	for i := from / 64; i < len(closing); i++ {
		if word := closing[i] & fit[i] & span(i, from, len(fit)*64); word != 0 {
			return i*64 + bits.TrailingZeros64(word)
		}
	}
	return -1
}
