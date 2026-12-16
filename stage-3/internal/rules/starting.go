package rules

import "slices"

// Starting is the starting policy of stage 3: the open exposures by weight, each closed by the
// oldest release that closes it and that rule 3 allows to add by itself, walking the list again
// after every addition; and when a walk adds nothing, one set of upgrades with the fewest
// members for the first exposure that has one.
func Starting(in *Input) []Upgrade {
	d := NewDraft(in)
	newWalk(d).run(false)
	return d.upgrades
}

// walk goes through the exposures for the policy. It remembers for every pair of a deployment
// and a package what the policy would do with it, and looks again only at what an addition can
// have changed: the packages linked to the one upgraded, on that deployment, and everything
// once the last slot is taken.
type walk struct {
	d     *Draft
	pairs []pair
	first []int // by deployment: where its pairs begin, and one more for the end

	single, set []int  // by deployment: its first pair for either, or -1
	stale       []bool // by deployment
	refused     []int  // the pairs that have refusals
}

// pair is a package that a deployment open today runs.
type pair struct {
	deployment      int
	running         *Running
	single, set     candidate
	stale, staleSet bool
	refused         []refusal
}

// candidate is the heaviest exposure of a pair that the policy can act on, or none when
// advisory is -1.
type candidate struct {
	weight   int64
	advisory int
	release  int // for a single upgrade
}

// refusal is an exposure that no set closes, as things are.
type refusal struct {
	advisory int
	forSlots bool // a slot taken elsewhere may change that
}

var none = candidate{advisory: -1}

func newWalk(d *Draft) *walk {
	in := d.m.in
	total := 0
	for i := range in.Deployments {
		if d.m.open[i] {
			total += len(in.Deployments[i].Running)
		}
	}
	w := &walk{d: d, pairs: make([]pair, 0, total), first: make([]int, len(in.Deployments)+1),
		single: make([]int, len(in.Deployments)), set: make([]int, len(in.Deployments)),
		stale: make([]bool, len(in.Deployments))}
	for i := range in.Deployments {
		w.first[i] = len(w.pairs)
		w.stale[i] = true
		if !d.m.open[i] {
			continue
		}
		for j := range in.Deployments[i].Running {
			w.pairs = append(w.pairs, pair{deployment: i, running: &in.Deployments[i].Running[j],
				stale: true, staleSet: true})
		}
	}
	w.first[len(in.Deployments)] = len(w.pairs)
	return w
}

// run goes on with the plan as the policy does. With untilFull it stops at the last slot, which
// is all that rule 4 asks for.
func (w *walk) run(untilFull bool) {
	for !(untilFull && w.d.Free() <= 0) {
		if u, ok := w.nextSingle(); ok {
			w.add([]Upgrade{u})
		} else if set := w.nextSet(); set != nil {
			w.add(set)
		} else {
			return
		}
	}
}

func (w *walk) add(set []Upgrade) {
	wasFull := w.d.Free() <= 0
	w.d.Add(set)
	if !wasFull && w.d.Free() <= 0 {
		for i := range w.pairs {
			w.pairs[i].stale, w.pairs[i].staleSet, w.pairs[i].refused = true, true, nil
		}
		for i := range w.stale {
			w.stale[i] = true
		}
		w.refused = w.refused[:0]
		return
	}
	for _, i := range w.refused {
		p := &w.pairs[i]
		if slices.ContainsFunc(p.refused, func(r refusal) bool { return r.forSlots }) {
			p.refused = slices.DeleteFunc(p.refused, func(r refusal) bool { return r.forSlots })
			p.staleSet, w.stale[p.deployment] = true, true
		}
	}
	deployment := set[0].Deployment
	w.stale[deployment] = true
	for i := w.first[deployment]; i < w.first[deployment+1]; i++ {
		p := &w.pairs[i]
		p.staleSet, p.refused = true, nil
		for _, u := range set {
			if p.running.Package == u.Package || slices.Contains(w.d.m.links[u.Package], p.running.Package) {
				p.stale = true
			}
		}
	}
}

// before tells whether the policy comes to the first candidate earlier: by weight, then
// deployment, then advisory.
func (w *walk) before(i int, a candidate, j int, b candidate) bool {
	p, q := &w.pairs[i], &w.pairs[j]
	switch {
	case a.weight != b.weight:
		return a.weight > b.weight
	case p.deployment != q.deployment:
		return p.deployment < q.deployment
	}
	return w.d.m.in.Packages[p.running.Package].Advisories[a.advisory].ID <
		w.d.m.in.Packages[q.running.Package].Advisories[b.advisory].ID
}

// refresh looks again at the single upgrades of the deployment's pairs, and finds its first.
func (w *walk) refresh(deployment int) {
	best := -1
	for i := w.first[deployment]; i < w.first[deployment+1]; i++ {
		p := &w.pairs[i]
		if p.stale {
			p.single, p.stale = w.singleFor(p), false
		}
		if p.single.advisory >= 0 && (best < 0 || w.before(i, p.single, best, w.pairs[best].single)) {
			best = i
		}
	}
	w.single[deployment] = best
}

// nextSingle is the upgrade the walk adds next, when some exposure can be closed by one.
func (w *walk) nextSingle() (Upgrade, bool) {
	best := -1
	for d := range w.stale {
		if w.stale[d] {
			w.refresh(d)
			w.stale[d] = false
			w.set[d] = -2 // to be looked at again
		}
		if i := w.single[d]; i >= 0 && (best < 0 || w.before(i, w.pairs[i].single, best, w.pairs[best].single)) {
			best = i
		}
	}
	if best < 0 {
		return Upgrade{}, false
	}
	p := &w.pairs[best]
	return Upgrade{p.deployment, p.running.Package, p.single.release}, true
}

// singleFor finds the heaviest exposure of the pair that one upgrade closes, and the oldest
// release that does.
func (w *walk) singleFor(p *pair) candidate {
	m, d := w.d.m, w.d
	pkg := p.running.Package
	if d.planned[p.deployment*len(m.in.Packages)+pkg] != 0 {
		return none
	}
	// What the others require of the package bounds the releases it can move to.
	from, to := p.running.Release+1, len(m.in.Packages[pkg].Releases)
	for _, h := range m.links[pkg] {
		release, _, runs := d.version(p.deployment, h)
		if !runs {
			continue
		}
		if q, ok := requirementOn(&m.in.Packages[h].Releases[release], pkg); ok {
			from, to = max(from, q.From), min(to, q.To)
		}
	}
	full := d.Free() <= 0
	releases := m.in.Packages[pkg].Releases
	advisories := m.in.Packages[pkg].Advisories
	criticality := m.in.Deployments[p.deployment].Criticality
	best := none
	for _, o := range p.running.Open {
		a := &advisories[o.Advisory]
		weight := Weight(criticality, a, o.FixBy, m.in.Day)
		if best.advisory >= 0 && (weight < best.weight ||
			weight == best.weight && a.ID > advisories[best.advisory].ID) {
			continue
		}
		for r := m.closing(pkg, o.Advisory, from); r >= 0 && r < to; r = m.closing(pkg, o.Advisory, r+1) {
			if full && d.price(pkg, r) != 0 {
				continue
			}
			if !slices.ContainsFunc(releases[r].Requires, func(q Requirement) bool {
				return !d.holds(p.deployment, q)
			}) {
				best = candidate{weight, o.Advisory, r}
				break
			}
		}
	}
	return best
}

// nextSet is the set the policy adds when no single upgrade closes anything, or nil.
func (w *walk) nextSet() []Upgrade {
	for {
		best := -1
		for d := range w.set {
			if w.set[d] == -2 {
				w.refreshSets(d)
			}
			if i := w.set[d]; i >= 0 && (best < 0 || w.before(i, w.pairs[i].set, best, w.pairs[best].set)) {
				best = i
			}
		}
		if best < 0 {
			return nil
		}
		p := &w.pairs[best]
		sets, costly, cut := w.d.closingSets(p.deployment, p.running.Package, p.set.advisory)
		if len(sets) > 0 {
			return sets[0]
		}
		if len(p.refused) == 0 {
			w.refused = append(w.refused, best)
		}
		p.refused = append(p.refused, refusal{p.set.advisory, costly && !cut})
		p.staleSet = true
		w.set[p.deployment] = -2
	}
}

func (w *walk) refreshSets(deployment int) {
	best := -1
	for i := w.first[deployment]; i < w.first[deployment+1]; i++ {
		p := &w.pairs[i]
		if p.staleSet {
			p.set, p.staleSet = w.setFor(i), false
		}
		if p.set.advisory >= 0 && (best < 0 || w.before(i, p.set, best, w.pairs[best].set)) {
			best = i
		}
	}
	w.set[deployment] = best
}

// setFor finds the heaviest exposure of the pair that a set may close: one with a closing
// release among the deployment's choices.
func (w *walk) setFor(i int) candidate {
	p := &w.pairs[i]
	m, d := w.d.m, w.d
	pkg := p.running.Package
	if d.planned[p.deployment*len(m.in.Packages)+pkg] != 0 || len(m.links[pkg]) == 0 || len(p.running.Open) == 0 {
		return none
	}
	c := d.choicesOf(p.deployment)
	v := c.at[m.pos[p.deployment*len(m.in.Packages)+pkg]-1]
	if v < 0 {
		return none // a single upgrade is the only set
	}
	choices := c.of(c.dom, v)
	stay := p.running.Release
	if count(choices) == 1 && has(choices, stay) {
		return none
	}
	advisories := m.in.Packages[pkg].Advisories
	criticality := m.in.Deployments[p.deployment].Criticality
	best := none
	for _, o := range p.running.Open {
		a := &advisories[o.Advisory]
		weight := Weight(criticality, a, o.FixBy, m.in.Day)
		if best.advisory >= 0 && (weight < best.weight ||
			weight == best.weight && a.ID > advisories[best.advisory].ID) ||
			slices.ContainsFunc(p.refused, func(r refusal) bool { return r.advisory == o.Advisory }) {
			continue
		}
		for r := m.closing(pkg, o.Advisory, stay+1); r >= 0; r = m.closing(pkg, o.Advisory, r+1) {
			if has(choices, r) {
				best = candidate{weight: weight, advisory: o.Advisory}
				break
			}
		}
	}
	return best
}
