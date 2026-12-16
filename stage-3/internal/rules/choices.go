package rules

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// choices are what the linked packages of one deployment may run after the plan, kept as
// bitsets of releases. The releases that have no partner for a linked package are removed, so
// that what is left can mostly be completed to a set.
type choices struct {
	vars []variable
	at   []int // by index into Running: the variable, or -1
	dom  []uint64
}

// variable is one package of the deployment that requirements tie to others.
type variable struct {
	pkg, stay int // stay is the release that runs today
	from, to  int // its words in dom
	planned   bool
	next      []int // the variables linked to it
}

func (c *choices) of(dom []uint64, v int) []uint64 { return dom[c.vars[v].from:c.vars[v].to] }

// signature says what the deployment runs today and after the plan. Deployments with the same
// signature have the same choices and the same sets.
func (d *Draft) signature(deployment int, key []byte) []byte {
	running := d.m.in.Deployments[deployment].Running
	for i := range running {
		p := running[i].Package
		key = binary.LittleEndian.AppendUint16(key, uint16(p))
		key = binary.LittleEndian.AppendUint16(key, uint16(running[i].Release))
		key = binary.LittleEndian.AppendUint16(key, uint16(d.planned[deployment*len(d.m.in.Packages)+p]))
	}
	return key
}

// choicesOf returns the deployment's choices, narrowed until they agree with one another.
func (d *Draft) choicesOf(deployment int) *choices {
	if c := d.choices[deployment]; c != nil {
		return c
	}
	m := d.m
	running := m.in.Deployments[deployment].Running
	c := &choices{at: make([]int, len(running))}
	words := 0
	for i := range running {
		c.at[i] = -1
	}
	c.vars = make([]variable, 0, len(running))
	// In package order, so that deployments that run the same lay their choices out alike.
	for p := range m.in.Packages {
		i := int(m.pos[deployment*len(m.in.Packages)+p]) - 1
		if i < 0 || !slices.ContainsFunc(m.links[p], func(q int) bool { return m.runs(deployment, q) != nil }) {
			continue
		}
		c.at[i] = len(c.vars)
		c.vars = append(c.vars, variable{pkg: p, stay: running[i].Release, from: words,
			to: words + m.words(p), planned: d.planned[deployment*len(m.in.Packages)+p] != 0})
		words += m.words(p)
	}
	links := 0
	for v := range c.vars {
		links += len(m.links[c.vars[v].pkg])
	}
	next := make([]int, 0, links)
	for v := range c.vars {
		from := len(next)
		for _, q := range m.links[c.vars[v].pkg] {
			if i := m.pos[deployment*len(m.in.Packages)+q]; i != 0 {
				next = append(next, c.at[i-1])
			}
		}
		c.vars[v].next = next[from:len(next):len(next)]
	}

	key := d.signature(deployment, nil)
	known := d.mem.choices
	if d.Free() <= 0 {
		known = d.alike
	}
	if dom, ok := known[string(key)]; ok {
		c.dom = slices.Clone(dom)
		d.choices[deployment] = c
		return c
	}
	c.dom = make([]uint64, words)
	all := make([]int, len(c.vars))
	for i := range c.vars {
		all[i] = i
		v, dom := &c.vars[i], c.of(c.dom, i)
		if v.planned {
			put(dom, d.at(deployment, v.pkg))
			continue
		}
		copy(dom, m.fit[v.pkg])
		for k := range m.needs[v.pkg] {
			if nd := &m.needs[v.pkg][k]; m.runs(deployment, nd.pkg) == nil {
				and(dom, m.met(v.pkg, nd, -1))
			}
		}
		trim(dom, v.stay+1, len(m.in.Packages[v.pkg].Releases))
		if d.Free() <= 0 { // only what is on the plan already costs nothing
			if t := d.taken[v.pkg]; t != nil {
				and(dom, t)
			} else {
				clear(dom)
			}
		}
		put(dom, v.stay)
	}
	d.propagate(c, c.dom, all, nil)
	if d.Free() <= 0 {
		if d.alike == nil {
			d.alike = map[string][]uint64{}
		}
		d.alike[string(key)] = slices.Clone(c.dom)
	} else {
		d.mem.grow(len(key) + 8*len(c.dom) + 64)
		if d.mem.choices == nil {
			d.mem.choices = map[string][]uint64{}
		}
		d.mem.choices[string(key)] = slices.Clone(c.dom)
	}
	d.choices[deployment] = c
	return c
}

// narrow brings the choices of a deployment up to date after the set joined the plan.
func (d *Draft) narrow(set []Upgrade) {
	if len(set) == 0 {
		return
	}
	deployment := set[0].Deployment
	c := d.choices[deployment]
	if c == nil {
		return
	}
	var changed []int
	for _, u := range set {
		v := c.at[d.m.pos[deployment*len(d.m.in.Packages)+u.Package]-1]
		if v < 0 {
			continue
		}
		c.vars[v].planned = true
		dom := c.of(c.dom, v)
		clear(dom)
		put(dom, u.Release)
		changed = append(changed, v)
	}
	if !d.propagate(c, c.dom, changed, nil) {
		d.choices[deployment] = nil // the set was not one that Allows accepts
	}
}

// propagate removes from the neighbours of the changed variables every release that has no
// partner left, and goes on from those that lost one. It reports false when some package has
// no release left, or when the steps ran out.
func (d *Draft) propagate(c *choices, dom []uint64, changed []int, steps *int) bool {
	// A variable is queued at most once at a time, so the queue never outgrows the variables.
	queued := make([]bool, len(c.vars))
	queue := append(make([]int, 0, len(c.vars)), changed...)
	for _, v := range queue {
		queued[v] = true
	}
	for len(queue) > 0 {
		b := queue[len(queue)-1]
		queue, queued[b] = queue[:len(queue)-1], false
		for _, a := range c.vars[b].next {
			if steps != nil {
				if *steps <= 0 {
					return false
				}
				*steps--
			}
			lost, left := d.revise(c, dom, a, b)
			if !lost {
				continue
			}
			if !left {
				return false
			}
			if !queued[a] {
				queue, queued[a] = append(queue, a), true
			}
		}
	}
	return true
}

// revise removes the releases of a that nothing left of b may run beside, and tells whether
// there was one and whether any release of a is left. Two releases may run beside each other
// when the requirements of both hold; two packages that both stay as they are need not, for
// rule 3 leaves a requirement that was broken before alone.
func (d *Draft) revise(c *choices, dom []uint64, a, b int) (lost, left bool) {
	va, vb := &c.vars[a], &c.vars[b]
	mine, theirs := c.of(dom, a), c.of(dom, b)
	mineAsks, theirsAsk := d.m.requires(va.pkg, vb.pkg), d.m.requires(vb.pkg, va.pkg)
	stays := !vb.planned && has(theirs, vb.stay)
	keep := stays && !va.planned && has(mine, va.stay) // va.stay needs no partner
	switch {
	case mineAsks == nil && theirsAsk == nil:
		return false, true
	case mineAsks == nil:
		// Only b asks: a release of a has a partner when some release of b left accepts it.
		var accepted [releaseWords]uint64
		if len(mine) <= releaseWords {
			releases := len(d.m.in.Packages[va.pkg].Releases)
			each(theirs, func(y int) bool {
				from, to := max(int(theirsAsk.from[y]), 0), min(int(theirsAsk.to[y]), releases)
				for i := from / 64; i*64 < to; i++ {
					accepted[i] |= span(i, from, to)
				}
				return true
			})
			if keep {
				put(accepted[:], va.stay)
			}
			for w := range mine {
				lost = lost || mine[w]&^accepted[w] != 0
				mine[w] &= accepted[w]
				left = left || mine[w] != 0
			}
			return lost, left
		}
	}
	releases := len(d.m.in.Packages[vb.pkg].Releases)
	lowest, highest := bounds(theirs)
	for w := range mine {
		for rest := mine[w]; rest != 0; rest &= rest - 1 {
			x := w*64 + bits.TrailingZeros64(rest)
			if keep && x == va.stay {
				continue
			}
			from, to := 0, releases
			if mineAsks != nil {
				from, to = max(int(mineAsks.from[x]), 0), min(int(mineAsks.to[x]), releases)
			}
			partner := theirsAsk == nil && (from <= lowest && lowest < to || from <= highest && highest < to)
			if !partner && from <= highest && lowest < to {
				var accept []uint64 // the releases of b that accept x; nil for all
				if theirsAsk != nil {
					accept = d.m.met(vb.pkg, theirsAsk, x)
				}
				for i := from / 64; i*64 < to && !partner; i++ {
					word := theirs[i] & span(i, from, to)
					if accept != nil {
						word &= accept[i]
					}
					partner = word != 0
				}
			}
			if !partner {
				mine[w] &^= 1 << (x % 64)
				lost = true
			}
		}
		left = left || mine[w] != 0
	}
	return lost, left
}

// releaseWords is up to how many words of releases a package is revised without allocating.
const releaseWords = 8

// bounds are the lowest and highest member of a set that is not empty.
func bounds(set []uint64) (lowest, highest int) {
	lowest = -1
	for i, w := range set {
		if w == 0 {
			continue
		}
		if lowest < 0 {
			lowest = i*64 + bits.TrailingZeros64(w)
		}
		highest = i*64 + 63 - bits.LeadingZeros64(w)
	}
	return lowest, highest
}
