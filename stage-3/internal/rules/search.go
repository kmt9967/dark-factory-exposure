package rules

import (
	"encoding/binary"
	"math"
	"slices"
)

// The bound on the search for sets of upgrades, counted in steps and never in time so that a
// plan does not depend on the machine. A step is one package's releases checked against those
// of one linked package. A search that reaches its bound answers with what it has found by
// then, which may be nothing; an exposure is then passed over.
const (
	searchSteps     = 20_000  // for one search
	deploymentSteps = 200_000 // for all the searches on one deployment, so that none pays for another
)

// found is a set that a search ended on.
type found struct {
	set  []Upgrade
	cost int
}

type search struct {
	d          *Draft
	c          *choices
	deployment int
	want       int     // how many sets
	bySize     bool    // any set with the fewest upgrades will do, whatever slots it takes
	first      bool    // any set at all will do
	sets       []found // the best so far: fewest upgrades, then fewest slots
	steps      int
	costly     bool // some set was left out because too few slots are free
}

// Sets returns up to max sets that move the package of the deployment to exactly the release
// and that Allows accepts, those with the fewest upgrades first, then those with the fewest
// slots.
func (d *Draft) Sets(deployment, pkg, release, max int) [][]Upgrade {
	u := Upgrade{deployment, pkg, release}
	if max <= 0 || d.problem(u) != "" {
		return nil
	}
	allowed := make([]uint64, d.m.words(pkg))
	put(allowed, release)
	sets, _, _ := d.find(deployment, pkg, allowed, search{want: max})
	return sets
}

// Closing returns a set with the fewest upgrades that closes the exposure of the package to
// its advisory and that Allows accepts, or nil when there is none.
func (d *Draft) Closing(deployment, pkg, advisory int) []Upgrade {
	sets, _, _ := d.closingSets(deployment, pkg, advisory)
	if len(sets) == 0 {
		return nil
	}
	return sets[0]
}

// closingSets is find for the releases that close an exposure.
func (d *Draft) closingSets(deployment, pkg, advisory int) (sets [][]Upgrade, costly, cut bool) {
	if deployment < 0 || deployment >= len(d.m.in.Deployments) || !d.m.open[deployment] {
		return nil, false, false
	}
	running := d.m.runs(deployment, pkg)
	if running == nil || d.planned[deployment*len(d.m.in.Packages)+pkg] != 0 {
		return nil, false, false
	}
	allowed := slices.Clone(d.m.closing(pkg, advisory))
	trim(allowed, running.Release+1, len(d.m.in.Packages[pkg].Releases))
	return d.find(deployment, pkg, allowed, search{want: 1, bySize: true})
}

// shared finds one set with the fewest upgrades that moves the package to an allowed release.
// Deployments that run the same, with the same on the plan, share the answer: when a set was
// found for one with slots to spare for any other, it is as small as any for the next, and no
// search is needed if the plan still has room for it.
func (d *Draft) shared(deployment, pkg int, allowed []uint64) (set []Upgrade, costly, cut bool) {
	key := d.signature(deployment, nil)
	key = binary.AppendUvarint(key, uint64(pkg))
	for _, w := range allowed {
		key = binary.LittleEndian.AppendUint64(key, w)
	}
	if answer, ok := d.answers[string(key)]; ok {
		if answer == nil {
			return nil, false, false
		}
		set = slices.Clone(answer)
		for i := range set {
			set[i].Deployment = deployment
		}
		if d.Allows(set) {
			return set, false, false
		}
		set = nil
	}
	if d.Free() < len(d.m.in.Deployments[deployment].Running) && len(d.m.links[pkg]) > 0 {
		if none, dear := d.beyond(d.answer(deployment, pkg, allowed), deployment, pkg, allowed); none || dear {
			return nil, dear, false
		}
	}
	sets, costly, cut := d.find(deployment, pkg, allowed, search{want: 1, bySize: true})
	if len(sets) > 0 {
		set = sets[0]
	}
	if !costly && !cut {
		if d.answers == nil {
			d.answers = map[string][]Upgrade{}
		}
		d.answers[string(key)] = set
	}
	return set, costly, cut
}

// find returns the best sets that move the package to one of the allowed releases, all newer
// than what runs: fewest upgrades first and, unless bySize, then fewest slots; or, with first,
// the first it comes to. s says which of these and how many. costly tells that a set was left
// out for lack of slots, cut that a bound was reached.
func (d *Draft) find(deployment, pkg int, allowed []uint64, s search) (sets [][]Upgrade, costly, cut bool) {
	i := int(d.m.pos[deployment*len(d.m.in.Packages)+pkg]) - 1
	c := d.choicesOf(deployment)
	if c.at[i] < 0 { // nothing is tied to the package: it moves alone or not at all
		each(allowed, func(r int) bool {
			u := []Upgrade{{deployment, pkg, r}}
			if d.Allows(u) {
				sets = append(sets, u)
			} else {
				costly = costly || d.Cost(u) > d.Free()
			}
			return len(sets) < s.want
		})
		return sets, costly, false
	}
	target := c.at[i]
	dom := slices.Clone(c.dom)
	mine := c.of(dom, target)
	for w := range mine {
		mine[w] &= allowed[w]
	}
	if count(mine) == 0 {
		return nil, false, false
	}
	s.d, s.c, s.deployment = d, c, deployment
	s.steps = min(searchSteps, deploymentSteps-int(d.spent[deployment]))
	start := s.steps
	if d.propagate(c, dom, []int{target}, &s.steps) {
		s.visit(dom)
	}
	d.spent[deployment] += int32(start - s.steps)
	for _, f := range s.sets {
		sets = append(sets, f.set)
	}
	// With no slot left, no set will ever cost less than it does now.
	return sets, s.costly && d.Free() > 0, s.steps <= 0
}

// visit looks at what is left of the choices. A package that can no longer stay as it is has to
// move; when each of those has one release left, they are a set: everything else stays, which
// the narrowing has shown to agree with them. Otherwise one of them is tried release by
// release: first those that are on the plan already and cost nothing, then oldest first.
func (s *search) visit(dom []uint64) {
	size, cost, branch, fewest := 0, 0, -1, math.MaxInt
	for i := range s.c.vars {
		v := &s.c.vars[i]
		mine := s.c.of(dom, i)
		if v.planned || has(mine, v.stay) {
			continue
		}
		size++
		n := count(mine)
		if t := s.d.taken[v.pkg]; t == nil || !intersect(mine, t) {
			cost++ // no release it can move to is on the plan already
		}
		if n > 1 && n < fewest {
			branch, fewest = i, n
		}
	}
	if cost > s.d.Free() {
		s.costly = true
		return
	}
	if !s.better(size, cost) {
		return
	}
	if branch < 0 {
		s.keep(dom, size, cost)
		return
	}
	taken := s.d.taken[s.c.vars[branch].pkg]
	for _, free := range [2]bool{true, false} {
		each(s.c.of(dom, branch), func(r int) bool {
			if free != (taken != nil && has(taken, r)) {
				return true
			}
			child := slices.Clone(dom)
			mine := s.c.of(child, branch)
			clear(mine)
			put(mine, r)
			if s.d.propagate(s.c, child, []int{branch}, &s.steps) {
				s.visit(child)
			}
			// The sets below this one have at least its packages: stop when none can be better.
			return s.steps > 0 && s.better(size, cost)
		})
		if s.steps <= 0 || !s.better(size, cost) {
			return
		}
	}
}

// better tells whether a set of that size and cost would be among the wanted ones.
func (s *search) better(size, cost int) bool {
	if len(s.sets) < s.want {
		return true
	}
	if s.first {
		return false
	}
	worst := s.sets[len(s.sets)-1]
	return size < len(worst.set) || !s.bySize && size == len(worst.set) && cost < worst.cost
}

func (s *search) keep(dom []uint64, size, cost int) {
	set := make([]Upgrade, 0, size)
	for i := range s.c.vars {
		v := &s.c.vars[i]
		mine := s.c.of(dom, i)
		if v.planned || has(mine, v.stay) {
			continue
		}
		each(mine, func(r int) bool {
			set = append(set, Upgrade{s.deployment, v.pkg, r})
			return false
		})
	}
	at := len(s.sets)
	for at > 0 && (size < len(s.sets[at-1].set) || size == len(s.sets[at-1].set) && cost < s.sets[at-1].cost) {
		at--
	}
	s.sets = slices.Insert(s.sets, at, found{set, cost})
	if len(s.sets) > s.want {
		s.sets = s.sets[:s.want]
	}
}
