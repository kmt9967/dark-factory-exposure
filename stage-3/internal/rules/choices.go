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
func (d *Draft) signature(deployment int) []byte {
	key := make([]byte, 0, 4*len(d.m.in.Deployments[deployment].Running))
	for i := range d.m.in.Packages {
		if release, _, runs := d.version(deployment, i); runs {
			key = binary.AppendUvarint(key, uint64(i))
			key = binary.AppendUvarint(key, uint64(d.m.runs(deployment, i).Release))
			key = binary.AppendUvarint(key, uint64(release))
		}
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
	for v := range c.vars {
		for _, q := range m.links[c.vars[v].pkg] {
			if i := m.pos[deployment*len(m.in.Packages)+q]; i != 0 {
				c.vars[v].next = append(c.vars[v].next, c.at[i-1])
			}
		}
	}

	key := d.signature(deployment)
	if dom, ok := d.alike[string(key)]; ok {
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
	if d.alike == nil {
		d.alike = map[string][]uint64{}
	}
	d.alike[string(key)] = slices.Clone(c.dom)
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
	queued := make([]bool, len(c.vars))
	queue := slices.Clone(changed)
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
	releases := len(d.m.in.Packages[vb.pkg].Releases)
	for w := range mine {
		for rest := mine[w]; rest != 0; rest &= rest - 1 {
			x := w*64 + bits.TrailingZeros64(rest)
			if stays && x == va.stay && !va.planned {
				continue
			}
			from, to := 0, releases
			if mineAsks != nil {
				from, to = max(int(mineAsks.from[x]), 0), min(int(mineAsks.to[x]), releases)
			}
			var accept []uint64 // the releases of b that accept x; nil for all
			if theirsAsk != nil {
				accept = d.m.met(vb.pkg, theirsAsk, x)
			}
			partner := false
			for i := from / 64; i*64 < to && !partner; i++ {
				word := theirs[i] & span(i, from, to)
				if accept != nil {
					word &= accept[i]
				}
				partner = word != 0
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
