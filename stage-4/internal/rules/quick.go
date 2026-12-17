package rules

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"slices"
)

// Quick is a plan that keeps rules 3 and 4 and costs little, for when plans are waiting. It
// goes through the packages by the weight of their heaviest exposure, first adding single
// upgrades and then, while slots are free, sets; and then what takes no further slot. It does
// not follow the starting policy: the sets need not be the smallest.
func Quick(in *Input) []Upgrade {
	var key [sha256.Size]byte
	mem := in.Memory
	if mem != nil {
		mem.sync(in)
		key = mem.planKey(in)
		if plan := mem.recall(key); plan != nil {
			in.proven = &proof{nil, in.Day, in.Slots, plan}
			return slices.Clone(plan)
		}
	}
	d := NewDraft(in)
	d.join(d.fill())
	plan := append([]Upgrade{}, d.upgrades...)
	if mem != nil {
		mem.keep(key, plan)
	}
	in.proven = &proof{d.m, in.Day, in.Slots, plan}
	return d.upgrades
}

// wanted is a package with open exposures on a deployment open today.
type wanted struct {
	order    uint64 // the heaviest first, then by deployment
	running  *Running
	releases []uint64 // those newer than what runs that close one of the exposures
	none     bool     // no set closes any of them
}

func (d *Draft) wantedByWeight() []wanted {
	in := d.m.in
	var all []wanted
	var slab []uint64
	for i := range in.Deployments {
		if !d.m.open[i] {
			continue
		}
		for j := range in.Deployments[i].Running {
			running := &in.Deployments[i].Running[j]
			pkg := running.Package
			if len(running.Open) == 0 || d.planned[i*len(in.Packages)+pkg] != 0 {
				continue
			}
			from := len(slab)
			slab = append(slab, make([]uint64, d.m.words(pkg))...)
			releases := slab[from:len(slab):len(slab)]
			heaviest := int64(0)
			for _, o := range running.Open {
				if o.AcceptedOn(in.Day) {
					continue
				}
				or(releases, d.m.closing(pkg, o.Advisory))
				a := &in.Packages[pkg].Advisories[o.Advisory]
				heaviest = max(heaviest, int64(Weight(in.Deployments[i].Criticality, a, o.FixBy, in.Day)))
			}
			trim(releases, running.Release+1, len(in.Packages[pkg].Releases))
			if count(releases) > 0 {
				all = append(all, wanted{order: uint64(math.MaxUint32-heaviest)<<32 | uint64(i), running: running, releases: releases})
			}
		}
	}
	// Sorted by small keys without pointers, which is several times cheaper than sorting all.
	type key struct {
		order uint64
		at    int32
	}
	keys := make([]key, len(all))
	for i := range all {
		keys[i] = key{all[i].order, int32(i)}
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(a.at, b.at))
	})
	sorted := make([]wanted, len(all))
	for i, k := range keys {
		sorted[i] = all[k.at]
	}
	return sorted
}

// join adds, to a plan with no slot free, what takes none and closes an exposure that is not
// accepted: a release of a shared package that is on the plan already, for further
// deployments, and sets all of whose releases are. Rule 4 asks for none of it, and it is done
// while many plans wait, so it looks at as little as it can.
func (d *Draft) join(w *walk, all []wanted) {
	if d.Free() > 0 {
		return // fill has added everything that fits, free or not
	}
	n := len(d.m.in.Packages)
	var onPlan []uint64 // the wanted releases that are on the plan already
	moved := make([]bool, len(d.m.in.Deployments))
	for todo := all; len(todo) > 0; {
		for i := range todo {
			p := &todo[i]
			deployment, pkg := int(p.order&math.MaxUint32), p.running.Package
			// A release nothing has a slot for would take one. Most pairs end here.
			t := d.taken[pkg]
			if p.none || t == nil || !intersect(t, p.releases) || d.planned[deployment*n+pkg] != 0 {
				continue
			}
			onPlan = append(onPlan[:0], p.releases...)
			and(onPlan, t)
			var set []Upgrade
			if release := first(w.movable(deployment, p.running), onPlan); release >= 0 {
				set = []Upgrade{{deployment, pkg, release}}
			} else if d.linkedOnPlan(deployment, pkg) {
				// beyond rules out most sets for less than it costs to look them up.
				if none, dear := d.beyond(deployment, pkg, onPlan); !none && !dear {
					set, _ = d.some(w, deployment, pkg, onPlan)
				}
			}
			if set != nil {
				d.Add(set)
				moved[deployment] = true
			}
		}
		// An upgrade may let a linked package of its deployment move, and changes nothing else.
		var again []wanted
		for _, p := range todo {
			if moved[p.order&math.MaxUint32] && len(d.m.links[p.running.Package]) > 0 {
				again = append(again, p)
			}
		}
		clear(moved)
		todo = again
	}
}

// linkedOnPlan tells whether a set of more than one upgrade could move the package without
// taking a slot: such a set also moves a package linked to it, to a release on the plan.
func (d *Draft) linkedOnPlan(deployment, pkg int) bool {
	for _, q := range d.m.links[pkg] {
		if d.taken[q] != nil && d.m.runs(deployment, q) != nil && d.planned[deployment*len(d.m.in.Packages)+q] == 0 {
			return true
		}
	}
	return false
}

// fill adds to the plan until the slots are taken or no set closes another exposure. It
// returns what it walked through, for join.
func (d *Draft) fill() (*walk, []wanted) {
	w := &walk{d: d}
	if d.Free() <= 0 {
		return w, nil // with no slot to fill nothing is on the plan to join either
	}
	all := d.wantedByWeight()
	d.fillSlots(w, all)
	return w, all
}

// fillSlots is fill's two rounds: single upgrades, then sets while slots are free.
func (d *Draft) fillSlots(w *walk, all []wanted) {
	n := len(d.m.in.Packages)
	var one [1]Upgrade
	for _, p := range all {
		if d.Free() <= 0 {
			return
		}
		deployment, pkg := int(p.order&math.MaxUint32), p.running.Package
		if d.planned[deployment*n+pkg] != 0 {
			continue
		}
		if a := d.answer(deployment, pkg, p.releases); a.single >= 0 {
			one[0] = Upgrade{deployment, pkg, a.single}
			d.Add(one[:])
		}
	}
	for {
		added, costly := false, false
		for i := range all {
			p := &all[i]
			if d.Free() <= 0 {
				return
			}
			deployment, pkg := int(p.order&math.MaxUint32), p.running.Package
			if p.none || d.planned[deployment*n+pkg] != 0 {
				continue
			}
			set, dear := d.pick(w, deployment, pkg, p.releases)
			costly = costly || dear
			if set != nil {
				d.Add(set)
				added = true
			}
			// What has no set now gets none by adding to the plan.
			p.none = set == nil && !dear
		}
		// Only a release that joined the plan since can bring a set within the slots.
		if !added || !costly {
			return
		}
	}
}

// answer is what the deployment can do for the package as the plan stands, however many slots
// are left. It depends on nothing but what the deployment runs and is planned to run, the
// packages and the releases asked for, so it is kept for the next plan under those.
func (d *Draft) answer(deployment, pkg int, allowed []uint64) *answer {
	key := d.signature(deployment, d.key[:0])
	key = binary.AppendUvarint(key, uint64(pkg))
	for _, word := range allowed {
		key = binary.LittleEndian.AppendUint64(key, word)
	}
	d.key = key
	if a := d.mem.answers[string(key)]; a != nil {
		return a
	}
	s := d.clean(deployment)
	w := walk{d: s}
	a := &answer{single: first(w.movable(deployment, d.m.runs(deployment, pkg)), allowed)}
	d.mem.grow(len(key) + 80)
	if d.mem.answers == nil {
		d.mem.answers = map[string]*answer{}
	}
	d.mem.answers[string(key)] = a
	return a
}

// clean is a draft with no limit of slots and no release taken, that has on its plan what this
// one has for the deployment.
func (d *Draft) clean(deployment int) *Draft {
	s := d.scratch
	if s == nil {
		in := d.m.in
		s = &Draft{m: d.m, mem: d.mem, slots: math.MaxInt, planned: make([]int32, len(d.planned)),
			taken: make([][]uint64, len(in.Packages)), spent: make([]int32, len(in.Deployments)),
			choices: make([]*choices, len(in.Deployments))}
		d.scratch = s
	}
	n := len(d.m.in.Packages)
	copy(s.planned[deployment*n:(deployment+1)*n], d.planned[deployment*n:])
	s.spent[deployment], s.choices[deployment] = 0, nil
	return s
}

// pick is a set that moves the package to an allowed release and that Allows accepts, or nil.
// costly tells that there may be one with more slots free.
func (d *Draft) pick(w *walk, deployment, pkg int, allowed []uint64) (set []Upgrade, costly bool) {
	a := d.answer(deployment, pkg, allowed)
	switch {
	case a.single >= 0:
		set = []Upgrade{{deployment, pkg, a.single}}
	case len(d.m.links[pkg]) == 0:
		return nil, false
	default:
		if !a.known {
			// Do not look even once for a set that could not fit.
			if none, dear := d.beyond(deployment, pkg, allowed); none || dear {
				return nil, dear
			}
			s := d.clean(deployment)
			found, _, _ := s.seek(&walk{d: s}, deployment, pkg, allowed)
			a.set, a.known = found, true
			d.mem.grow(24 * len(found))
		}
		if a.set == nil {
			return nil, false
		}
		set = slices.Clone(a.set)
		for i := range set {
			set[i].Deployment = deployment
		}
	}
	if d.Allows(set) {
		return set, false
	}
	// Too few slots are free for that one: look for another that fits.
	return d.some(w, deployment, pkg, allowed)
}

// some is pick by looking, with the slots that are left. Deployments that run the same, with
// the same on the plan, share the answer for as long as the draft lives.
func (d *Draft) some(w *walk, deployment, pkg int, allowed []uint64) (set []Upgrade, costly bool) {
	if d.excluded(deployment, pkg, allowed) {
		return nil, false
	}
	running := d.m.runs(deployment, pkg)
	if release := first(w.movable(deployment, running), allowed); release >= 0 {
		return []Upgrade{{deployment, pkg, release}}, false
	}
	if len(d.m.links[pkg]) == 0 {
		return nil, false
	}
	key := d.signature(deployment, nil)
	key = binary.AppendUvarint(key, uint64(pkg))
	for _, word := range allowed {
		key = binary.LittleEndian.AppendUint64(key, word)
	}
	if answer, ok := d.quick[string(key)]; ok {
		if answer == nil {
			return nil, false
		}
		set = slices.Clone(answer)
		for i := range set {
			set[i].Deployment = deployment
		}
		if d.Allows(set) {
			return set, false
		}
	}
	set, costly, cut := d.seek(w, deployment, pkg, allowed)
	// With no slot left, what did not fit will not fit later either.
	if !cut && (!costly || d.Free() <= 0) {
		if d.quick == nil {
			d.quick = map[string][]Upgrade{}
		}
		d.quick[string(key)] = set
	}
	return set, costly
}

// seek finds a set: by following what the release forces, and if that fails by searching.
func (d *Draft) seek(w *walk, deployment, pkg int, allowed []uint64) (set []Upgrade, costly, cut bool) {
	if d.excluded(deployment, pkg, allowed) {
		return nil, false, false
	}
	if none, dear := d.beyond(deployment, pkg, allowed); none || dear {
		return nil, dear, false
	}
	sure, tries := true, 0
	each(allowed, func(release int) bool {
		if tries++; tries > followTries {
			sure = false
			return false
		}
		var forced bool
		set, forced = d.follow(w, deployment, pkg, release)
		sure = sure && forced
		return set == nil
	})
	if set == nil && !sure {
		var sets [][]Upgrade
		sets, costly, cut = d.find(deployment, pkg, allowed, search{want: 1, first: true})
		if len(sets) > 0 {
			set = sets[0]
		}
	}
	return set, costly, cut
}

// excluded tells that the deployment's choices, where a search has narrowed them already,
// leave none of the releases.
func (d *Draft) excluded(deployment, pkg int, allowed []uint64) bool {
	c := d.choices[deployment]
	if c == nil {
		return false
	}
	v := c.at[d.m.pos[deployment*len(d.m.in.Packages)+pkg]-1]
	return v >= 0 && !intersect(allowed, c.of(c.dom, v))
}

// followTries is how many releases are tried the short way before the search.
const followTries = 4

// follow moves the package to the release and takes along what that forces, never going back.
// sure tells, when it found nothing, that there is nothing to find for this release: every
// move it made was the only one there was.
func (d *Draft) follow(w *walk, deployment, pkg, release int) (set []Upgrade, sure bool) {
	m, n := d.m, len(d.m.in.Packages)
	moved := []Upgrade{{deployment, pkg, release}}
	d.planned[deployment*n+pkg] = int32(release + 1)
	defer func() {
		for _, u := range moved {
			d.planned[deployment*n+u.Package] = 0
		}
	}()
	sure = true
	// take moves one more package, to a release that agrees with what has been moved.
	take := func(q int) bool {
		running := m.runs(deployment, q)
		if running == nil || d.planned[deployment*n+q] != 0 {
			return false
		}
		mask := slices.Clone(m.fit[q])
		from, to := running.Release+1, len(m.in.Packages[q].Releases)
		for _, u := range moved {
			if nd := m.requires(u.Package, q); nd != nil {
				from, to = max(from, int(nd.from[u.Release])), min(to, int(nd.to[u.Release]))
			}
		}
		trim(mask, from, to)
		if c := d.choices[deployment]; c != nil {
			if v := c.at[m.pos[deployment*n+q]-1]; v >= 0 {
				and(mask, c.of(c.dom, v))
			}
		}
		for k := range m.needs[q] {
			if nd := &m.needs[q][k]; d.planned[deployment*n+nd.pkg] != 0 {
				and(mask, m.met(q, nd, d.at(deployment, nd.pkg)))
			}
		}
		if d.Free() <= 0 {
			if t := d.taken[q]; t != nil {
				and(mask, t)
			} else {
				clear(mask)
			}
		}
		choices := count(mask)
		if choices == 0 {
			return false
		}
		next := -1
		if choices > 1 {
			sure = false
			// Best is one that asks for nothing further, then one that takes no slot.
			next = first(w.movable(deployment, running), mask)
			if t := d.taken[q]; next < 0 && t != nil {
				next = first(mask, t)
			}
		}
		if next < 0 {
			next = first(mask, mask)
		}
		moved = append(moved, Upgrade{deployment, q, next})
		d.planned[deployment*n+q] = int32(next + 1)
		return true
	}
	for k := 0; k < len(moved); k++ {
		u := moved[k]
		for _, q := range m.in.Packages[u.Package].Releases[u.Release].Requires {
			if !d.holds(deployment, q) && (q.Package < 0 || !take(q.Package)) {
				return nil, sure
			}
		}
		for _, h := range m.links[u.Package] {
			nd := m.requires(h, u.Package)
			if nd == nil {
				continue
			}
			if at := d.at(deployment, h); at >= 0 && !nd.accepts(at, u.Release) && !take(h) {
				return nil, sure
			}
		}
	}
	if d.Cost(moved) > d.Free() || !d.keeps(deployment, moved) {
		return nil, false
	}
	return slices.Clone(moved), false
}
