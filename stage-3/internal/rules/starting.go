package rules

import (
	"math"
	"math/bits"
	"slices"
)

// Starting is the starting policy of stage 3: the open exposures by weight, each closed by the
// oldest release that closes it and that rule 3 allows to add by itself, walking the list again
// after every addition; and when a walk adds nothing, one set of upgrades with the fewest
// members for the first exposure that has one.
func Starting(in *Input) []Upgrade {
	d := NewDraft(in)
	newWalk(d).run(false)
	return d.upgrades
}

// walk goes through the exposures for the policy. It does not walk the list anew after every
// addition: it keeps, for every pair of a deployment and a package, the first exposure the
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
}

// pair is a package that a deployment open today runs.
type pair struct {
	deployment  int
	running     *Running
	top         int32 // the index into Open of its heaviest exposure, or -1
	single, set candidate
	ideal       bool // single is the best the pair could ever be offered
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
	for i := range w.pairs {
		p := &w.pairs[i]
		if d.planned[p.deployment*len(in.Packages)+p.running.Package] != 0 {
			continue
		}
		advisories := in.Packages[p.running.Package].Advisories
		criticality, heaviest := in.Deployments[p.deployment].Criticality, int64(-1)
		for k := range p.running.Open {
			o := &p.running.Open[k]
			a := &advisories[o.Advisory]
			weight := Weight(criticality, a, o.FixBy, in.Day)
			if weight > heaviest || weight == heaviest && a.ID < advisories[p.running.Open[p.top].Advisory].ID {
				p.top, heaviest = int32(k), weight
			}
		}
		if w.look(i); p.single.advisory >= 0 {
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

// run goes on with the plan as the policy does. With untilFull it stops at the last slot, which
// is all that rule 4 asks for.
func (w *walk) run(untilFull bool) {
	var one [1]Upgrade
	for !(untilFull && w.d.Free() <= 0) {
		if u, ok := w.nextSingle(); ok {
			one[0] = u
			w.add(one[:])
		} else if set := w.nextSet(); set != nil {
			w.add(set)
		} else {
			return
		}
	}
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
	for i := from; i < to; i++ {
		w.pairs[i].refused, w.pairs[i].barren = nil, refusal{}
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

// look finds the heaviest exposure of the pair that one upgrade closes, and the oldest release
// that does.
func (w *walk) look(i int) {
	p := &w.pairs[i]
	m, d := w.d.m, w.d
	pkg := p.running.Package
	p.single, p.ideal = none, false
	if p.top < 0 || d.planned[p.deployment*len(m.in.Packages)+pkg] != 0 {
		return
	}
	mask := w.movable(p.deployment, p.running)
	top := &p.running.Open[p.top]
	closing := m.closing(pkg, top.Advisory)
	if release := first(mask, closing); release >= 0 {
		p.single = w.offer(p, top)
		p.single.release = release
		// The oldest there is: whatever else becomes possible will not be preferred.
		p.ideal = release == w.oldest(pkg, closing, p.running.Release+1)
		return
	}
	for k := range p.running.Open {
		o := &p.running.Open[k]
		release := first(mask, m.closing(pkg, o.Advisory))
		if release < 0 {
			continue
		}
		if c := w.offer(p, o); p.single.advisory < 0 || c.before(&p.single) {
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

// nextSet is the set the policy adds when no single upgrade closes anything, or nil.
func (w *walk) nextSet() []Upgrade {
	for {
		for _, deployment := range w.dirty {
			for i := w.first[deployment]; i < w.first[deployment+1]; i++ {
				w.pairs[i].set = w.setFor(i)
				w.set.fix(i)
			}
			w.stale[deployment] = false
		}
		w.dirty = w.dirty[:0]
		best, ok := w.set.head()
		if !ok {
			return nil
		}
		p := &w.pairs[best]
		set, costly, cut := w.d.shared(p.deployment, p.running.Package, w.targets(p.running, p.set.advisory))
		if set != nil {
			return set
		}
		w.refusing(best, costly && !cut)
		p.set = w.setFor(best)
		w.set.fix(best)
	}
}

// refusing notes that no set closes the pair's candidate. At the first such exposure it also
// asks whether a set closes any of the others, to be done with the pair at once if none does.
func (w *walk) refusing(i int, forSlots bool) {
	p := &w.pairs[i]
	first := len(p.refused) == 0 && !p.barren.held
	if first {
		w.refuse = append(w.refuse, i)
	}
	p.refused = append(p.refused, refusal{advisory: p.set.advisory, forSlots: forSlots})
	if !first || len(p.running.Open) == 1 {
		return
	}
	m := w.d.m
	union := make([]uint64, m.words(p.running.Package))
	for _, o := range p.running.Open {
		if o.Advisory != p.set.advisory {
			or(union, m.closing(p.running.Package, o.Advisory))
		}
	}
	trim(union, p.running.Release+1, len(m.in.Packages[p.running.Package].Releases))
	if set, costly, cut := w.d.shared(p.deployment, p.running.Package, union); set == nil {
		p.barren = refusal{held: true, forSlots: costly && !cut}
	}
}

// targets are the releases newer than what runs that close the exposure.
func (w *walk) targets(running *Running, advisory int) []uint64 {
	set := slices.Clone(w.d.m.closing(running.Package, advisory))
	trim(set, running.Release+1, len(w.d.m.in.Packages[running.Package].Releases))
	return set
}

// setFor finds the heaviest exposure of the pair that a set may close: one with a closing
// release among the deployment's choices.
func (w *walk) setFor(i int) candidate {
	p := &w.pairs[i]
	m, d := w.d.m, w.d
	pkg := p.running.Package
	if p.top < 0 || p.barren.held || len(m.links[pkg]) == 0 || d.planned[p.deployment*len(m.in.Packages)+pkg] != 0 {
		return none
	}
	c := d.choicesOf(p.deployment)
	v := c.at[m.pos[p.deployment*len(m.in.Packages)+pkg]-1]
	if v < 0 {
		return none // a single upgrade is the only set
	}
	choices := append(w.mask[:0], c.of(c.dom, v)...)
	w.mask = choices
	drop(choices, p.running.Release)
	if count(choices) == 0 {
		return none
	}
	best := none
	for k := range p.running.Open {
		o := &p.running.Open[k]
		if !intersect(choices, m.closing(pkg, o.Advisory)) ||
			slices.ContainsFunc(p.refused, func(r refusal) bool { return r.advisory == o.Advisory }) {
			continue
		}
		if c := w.offer(p, o); best.advisory < 0 || c.before(&best) {
			best = c
		}
	}
	return best
}
