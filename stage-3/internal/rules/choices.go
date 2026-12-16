package rules

import (
	"encoding/binary"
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
		p := running[i].Package
		if !slices.ContainsFunc(m.links[p], func(q int) bool { return m.runs(deployment, q) != nil }) {
			continue
		}
		c.at[i] = len(c.vars)
		c.vars = append(c.vars, variable{pkg: p, stay: running[i].Release, from: words,
			to: words + m.words(p), planned: d.planned[deployment*len(m.in.Packages)+p] != 0})
		words += m.words(p)
	}
	for v := range c.vars {
		for _, q := range m.links[c.vars[v].pkg] {
			if m.runs(deployment, q) != nil {
				c.vars[v].next = append(c.vars[v].next, c.at[m.pos[deployment*len(m.in.Packages)+q]-1])
			}
		}
	}

	// Deployments that run the same and have the same on the plan have the same choices.
	var key []byte
	for _, v := range c.vars {
		release, _, _ := d.version(deployment, v.pkg)
		key = binary.AppendUvarint(key, uint64(v.pkg))
		key = binary.AppendUvarint(key, uint64(v.stay))
		key = binary.AppendUvarint(key, uint64(release))
	}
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
			release, _, _ := d.version(deployment, v.pkg)
			put(dom, release)
			continue
		}
		put(dom, v.stay)
		releases := m.in.Packages[v.pkg].Releases
		full := d.Free() <= 0
		for r := v.stay + 1; r < len(releases); r++ {
			if !releases[r].Yanked && !(full && d.price(v.pkg, r) != 0) &&
				!slices.ContainsFunc(releases[r].Requires, func(q Requirement) bool {
					return m.runs(deployment, q.Package) == nil
				}) {
				put(dom, r)
			}
		}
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
			if !d.revise(c, dom, a, b) {
				continue
			}
			if count(c.of(dom, a)) == 0 {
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
// there was one. Two packages that both stay as they are need no partner: rule 3 leaves a
// requirement that was broken before alone.
func (d *Draft) revise(c *choices, dom []uint64, a, b int) bool {
	va, vb := &c.vars[a], &c.vars[b]
	table := d.m.compatible(va.pkg, vb.pkg)
	theirs := c.of(dom, b)
	w := len(theirs)
	stays := has(theirs, vb.stay) && !vb.planned
	mine := c.of(dom, a)
	removed := false
	each(mine, func(x int) bool {
		if !(stays && x == va.stay && !va.planned) && !intersect(table[x*w:(x+1)*w], theirs) {
			drop(mine, x)
			removed = true
		}
		return true
	})
	return removed
}
