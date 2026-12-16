package rules

import "slices"

// The walk's second move: when no single upgrade closes anything, a set for the first exposure
// that has one.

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
		if o.Advisory != p.set.advisory && !o.AcceptedOn(m.in.Day) {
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
		if o.AcceptedOn(m.in.Day) || !intersect(choices, m.closing(pkg, o.Advisory)) ||
			slices.ContainsFunc(p.refused, func(r refusal) bool { return r.advisory == o.Advisory }) {
			continue
		}
		if c := w.offer(p, o); best.advisory < 0 || c.before(&best) {
			best = c
		}
	}
	return best
}
