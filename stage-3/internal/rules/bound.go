package rules

import "math"

// A search for a set proves that there is none only by trying, and with few slots left most
// searches end that way. beyond says so for most of them without one: it follows only what
// every set has to move, and stops as soon as that takes more slots than are free.

// closure is the room beyond works in, kept by the draft.
type closure struct {
	on    []bool     // by package: every set moves it
	to    [][]uint64 // by package that is on: the releases it may move to
	list  []int      // the packages that are on
	queue []int
}

// add puts the package on, with the releases newer than what runs that some plan could move to.
func (c *closure) add(d *Draft, running *Running) []uint64 {
	pkg := running.Package
	c.on[pkg] = true
	c.list = append(c.list, pkg)
	to := c.to[pkg][:0]
	to = append(to, d.m.fit[pkg]...)
	trim(to, running.Release+1, len(d.m.in.Packages[pkg].Releases))
	c.to[pkg] = to
	return to
}

// beyond tells, of the sets that would move the package of the deployment to an allowed
// release, that there is none at all, or none within the slots that are left. Both are sure:
// false says nothing. With a slot free for every package the deployment runs, it does not look:
// no set can take more.
func (d *Draft) beyond(deployment, pkg int, allowed []uint64) (none, dear bool) {
	m, n := d.m, len(d.m.in.Packages)
	running := m.runs(deployment, pkg)
	if running == nil || d.Free() >= len(m.in.Deployments[deployment].Running) {
		return false, false
	}
	c := d.closure
	if c == nil {
		c = &closure{on: make([]bool, n), to: make([][]uint64, n)}
		d.closure = c
	}
	defer func() {
		for _, p := range c.list {
			c.on[p] = false
		}
		c.list, c.queue = c.list[:0], c.queue[:0]
	}()
	target := c.add(d, running)
	and(target, allowed)
	if count(target) == 0 {
		return true, false
	}
	c.queue = append(c.queue, pkg)
	for len(c.queue) > 0 {
		u := c.queue[len(c.queue)-1]
		c.queue = c.queue[:len(c.queue)-1]
		mine := c.to[u]
		// What every release left for u requires, at its widest.
		for k := range m.needs[u] {
			need := &m.needs[u][k]
			from, to := int32(math.MaxInt32), int32(-1)
			each(mine, func(r int) bool {
				from, to = min(from, need.from[r]), max(to, need.to[r])
				return from >= 0 || to < math.MaxInt32
			})
			q := need.pkg
			other := m.runs(deployment, q)
			switch {
			case from < 0 && to == math.MaxInt32: // some release asks nothing
			case other == nil:
				if from >= 0 {
					return true, false
				}
			case c.on[q]:
				before := count(c.to[q])
				trim(c.to[q], int(from), int(to))
				if left := count(c.to[q]); left == 0 {
					return true, false
				} else if left < before {
					c.queue = append(c.queue, q)
				}
			default:
				if at := d.at(deployment, q); int(from) <= at && at < int(to) {
					continue
				}
				if d.planned[deployment*n+q] != 0 {
					return true, false
				}
				set := c.add(d, other)
				trim(set, int(from), int(to))
				if count(set) == 0 {
					return true, false
				}
				c.queue = append(c.queue, q)
			}
		}
		// Those that require u and accept none of what it may move to have to move as well.
		for _, h := range m.links[u] {
			if c.on[h] {
				continue
			}
			need := m.requires(h, u)
			at := d.at(deployment, h)
			if need == nil || at < 0 {
				continue
			}
			accepted := false
			for w := range mine {
				accepted = accepted || mine[w]&span(w, int(need.from[at]), int(need.to[at])) != 0
			}
			if accepted {
				continue
			}
			if d.planned[deployment*n+h] != 0 {
				return true, false
			}
			if count(c.add(d, m.runs(deployment, h))) == 0 {
				return true, false
			}
			c.queue = append(c.queue, h)
		}
		// Each takes a slot, unless a release it may move to is on the plan already.
		cost := 0
		for _, p := range c.list {
			if t := d.taken[p]; t == nil || !intersect(c.to[p], t) {
				cost++
			}
		}
		if cost > d.Free() {
			return false, true
		}
	}
	return false, false
}
