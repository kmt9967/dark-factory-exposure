package rules

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// The tests in this file hold the package against the rules done the slow and obvious way,
// every combination tried, on many small random deployments: chains and cycles of
// requirements, missing and unknown packages, yanked releases, requirements broken before,
// few slots, shared releases, accepted exposures and withdrawn advisories.

func random(r *rand.Rand) *Input {
	in := &Input{Day: 7, Slots: r.IntN(7)}
	packages := 1 + r.IntN(5)
	for p := range packages {
		pkg := Package{Name: fmt.Sprintf("p%d", p), Shared: r.IntN(3) == 0}
		for range 1 + r.IntN(4) {
			release := Release{Yanked: r.IntN(9) == 0}
			for q := range packages {
				if q != p && r.IntN(4) == 0 {
					from, to := r.IntN(4), 4
					if r.IntN(2) == 0 {
						from, to = 0, 1+r.IntN(3)
					} else if r.IntN(2) == 0 {
						to = from + 1
					}
					release.Requires = append(release.Requires, Requirement{Package: q, From: from, To: to})
				}
			}
			if r.IntN(25) == 0 {
				release.Requires = append(release.Requires, Requirement{Package: -1})
			}
			pkg.Releases = append(pkg.Releases, release)
		}
		for a := range r.IntN(3) {
			inside := make([]bool, len(pkg.Releases))
			below := 1 + r.IntN(len(inside))
			for i := range inside {
				inside[i] = i < below && r.IntN(8) != 0
			}
			pkg.Advisories = append(pkg.Advisories, Advisory{ID: fmt.Sprintf("a%d-%d", r.IntN(9), p*10+a),
				Severity: []int{10, 50, 90}[r.IntN(3)], Exploited: []int64{-1, -1, 3}[r.IntN(3)], Inside: inside,
				Withdrawn: r.IntN(8) == 0})
		}
		in.Packages = append(in.Packages, pkg)
	}
	for d := range 1 + r.IntN(3) {
		deployment := Deployment{ID: fmt.Sprintf("d%d", d), Criticality: 1 + r.IntN(3)}
		for i := range deployment.Windows {
			deployment.Windows[i] = r.IntN(12) != 0
		}
		for p := range packages {
			if r.IntN(7) == 0 {
				continue
			}
			running := Running{Package: p, Release: r.IntN(len(in.Packages[p].Releases))}
			if r.IntN(2) == 0 {
				running.Release = 0
			}
			for a, adv := range in.Packages[p].Advisories {
				if adv.Inside[running.Release] && !adv.Withdrawn {
					// Mostly never accepted; else until a day before, on or after the plan's.
					until := []int64{-1, -1, -1, -1, -1, 6, 7, 9}[r.IntN(8)]
					running.Open = append(running.Open, Open{Advisory: a, FixBy: int64(5 + r.IntN(5)), AcceptedUntil: until})
				}
			}
			deployment.Running = append(deployment.Running, running)
		}
		r.Shuffle(len(deployment.Running), func(i, j int) {
			deployment.Running[i], deployment.Running[j] = deployment.Running[j], deployment.Running[i]
		})
		in.Deployments = append(in.Deployments, deployment)
	}
	return in
}

func runningOf(in *Input, d, p int) (Running, bool) {
	for _, r := range in.Deployments[d].Running {
		if r.Package == p {
			return r, true
		}
	}
	return Running{}, false
}

func slotsOf(in *Input, plan []Upgrade) int {
	slots, seen := 0, map[[2]int]bool{}
	for _, u := range plan {
		if in.Packages[u.Package].Shared {
			if seen[[2]int{u.Package, u.Release}] {
				continue
			}
			seen[[2]int{u.Package, u.Release}] = true
		}
		slots++
	}
	return slots
}

// consistent is rule 3 without slots, for every upgrade of the plan.
func consistent(in *Input, plan []Upgrade) bool {
	after := map[[2]int]int{}
	for _, u := range plan {
		running, ok := runningOf(in, u.Deployment, u.Package)
		if !ok || !in.Deployments[u.Deployment].OpenOn(in.Day) || u.Release <= running.Release ||
			u.Release >= len(in.Packages[u.Package].Releases) || in.Packages[u.Package].Releases[u.Release].Yanked {
			return false
		}
		if _, twice := after[[2]int{u.Deployment, u.Package}]; twice {
			return false
		}
		after[[2]int{u.Deployment, u.Package}] = u.Release
	}
	for d := range in.Deployments {
		for _, holder := range in.Deployments[d].Running {
			version, upgraded := after[[2]int{d, holder.Package}]
			if !upgraded {
				version = holder.Release
			}
			for _, q := range in.Packages[holder.Package].Releases[version].Requires {
				other, runs := Running{}, false
				if q.Package >= 0 {
					other, runs = runningOf(in, d, q.Package)
				}
				at, moved := after[[2]int{d, q.Package}]
				if !moved {
					at = other.Release
				}
				if (upgraded || moved) && !(runs && at >= q.From && at < q.To) {
					return false
				}
			}
		}
	}
	return true
}

func lawful(in *Input, plan []Upgrade) bool {
	return consistent(in, plan) && slotsOf(in, plan) <= in.Slots
}

// additions lists every set of upgrades of the deployment that rule 3 allows to add to the plan
// and that no smaller such set containing the required upgrade is part of.
func additions(in *Input, plan []Upgrade, d int, wanted func(Upgrade) bool) [][]Upgrade {
	var all [][]Upgrade
	running := in.Deployments[d].Running
	var choose func(i int, set []Upgrade)
	choose = func(i int, set []Upgrade) {
		if i == len(running) {
			if slices.ContainsFunc(set, wanted) && lawful(in, append(slices.Clone(plan), set...)) {
				all = append(all, slices.Clone(set))
			}
			return
		}
		choose(i+1, set)
		p := running[i].Package
		if slices.ContainsFunc(plan, func(u Upgrade) bool { return u.Deployment == d && u.Package == p }) {
			return
		}
		for r := running[i].Release + 1; r < len(in.Packages[p].Releases); r++ {
			choose(i+1, append(set, Upgrade{d, p, r}))
		}
	}
	choose(0, nil)
	var minimal [][]Upgrade
	for _, a := range all {
		if !slices.ContainsFunc(all, func(b []Upgrade) bool {
			return len(b) < len(a) && !slices.ContainsFunc(b, func(u Upgrade) bool { return !slices.Contains(a, u) })
		}) {
			minimal = append(minimal, a)
		}
	}
	return minimal
}

type listed struct {
	d, p, a int
	weight  int64
}

// exposures is the list the policy walks: the open exposures that are not accepted and that no
// upgrade on the plan covers, by weight, deployment and advisory.
func exposures(in *Input, plan []Upgrade) (all []listed) {
	for d := range in.Deployments {
		for _, r := range in.Deployments[d].Running {
			if slices.ContainsFunc(plan, func(u Upgrade) bool { return u.Deployment == d && u.Package == r.Package }) {
				continue
			}
			for _, o := range r.Open {
				if o.AcceptedUntil >= in.Day {
					continue
				}
				a := &in.Packages[r.Package].Advisories[o.Advisory]
				all = append(all, listed{d, r.Package, o.Advisory,
					Weight(in.Deployments[d].Criticality, a, o.FixBy, in.Day)})
			}
		}
	}
	slices.SortFunc(all, func(a, b listed) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(a.d, b.d),
			cmp.Compare(in.Packages[a.p].Advisories[a.a].ID, in.Packages[b.p].Advisories[b.a].ID))
	})
	return all
}

func closes(in *Input, e listed, u Upgrade) bool {
	return u.Deployment == e.d && u.Package == e.p && !in.Packages[e.p].Advisories[e.a].Inside[u.Release]
}

// single is the next upgrade by itself of the walk that has got to position at of the list, and
// the position behind the exposure it closes.
func single(in *Input, plan []Upgrade, at int) (Upgrade, int, bool) {
	for i, e := range exposures(in, nil) {
		if i < at || slices.ContainsFunc(plan, func(u Upgrade) bool { return u.Deployment == e.d && u.Package == e.p }) {
			continue
		}
		running, _ := runningOf(in, e.d, e.p)
		for r := running.Release + 1; r < len(in.Packages[e.p].Releases); r++ {
			u := Upgrade{e.d, e.p, r}
			if closes(in, e, u) && lawful(in, append(slices.Clone(plan), u)) {
				return u, i + 1, true
			}
		}
	}
	return Upgrade{}, 0, false
}

// firstSets are the sets for the first exposure on the list that has any.
func firstSets(in *Input, plan []Upgrade) (listed, [][]Upgrade) {
	for _, e := range exposures(in, plan) {
		if sets := additions(in, plan, e.d, func(u Upgrade) bool { return closes(in, e, u) }); len(sets) > 0 {
			return e, sets
		}
	}
	return listed{}, nil
}

func shortest(in *Input, plan []Upgrade, sets [][]Upgrade) (size, slots int) {
	size, slots = 1<<30, 1<<30
	for _, s := range sets {
		cost := slotsOf(in, append(slices.Clone(plan), s...)) - slotsOf(in, plan)
		if len(s) < size || len(s) == size && cost < slots {
			size, slots = len(s), cost
		}
	}
	return size, slots
}

func same(a, b []Upgrade) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(u Upgrade) bool { return !slices.Contains(b, u) })
}

const trials = 20000

func TestStartingFollowsThePolicyOfTheSpecification(t *testing.T) {
	sets, larger, onward := 0, 0, 0
	for seed := range uint64(trials) {
		in := random(rand.New(rand.NewPCG(seed, 1)))
		d := NewDraft(in)
		w := newWalk(d)
		var plan []Upgrade
		at := 0 // where the walk has got to in the list
		for {
			added := step(w)
			u, next, ok := single(in, plan, at)
			if !ok { // the walk is at its end: the next one starts from the top
				u, next, ok = single(in, plan, 0)
			} else if first, _, _ := single(in, plan, 0); first != u {
				onward++
			}
			if ok {
				at = next
				if !same(added, []Upgrade{u}) {
					t.Fatalf("seed %d after %v: added %v, the walk adds %v\n%+v", seed, plan, added, u, in)
				}
			} else if e, all := firstSets(in, plan); len(all) > 0 {
				size, _ := shortest(in, plan, all)
				if !slices.ContainsFunc(all, func(s []Upgrade) bool { return same(s, added) }) ||
					len(added) != size {
					t.Fatalf("seed %d after %v: added %v, wanted a set for %+v of %d among %v\n%+v",
						seed, plan, added, e, size, all, in)
				}
				sets++
				at = 0
				if size > 1 {
					larger++
				}
			} else if added != nil {
				t.Fatalf("seed %d after %v: added %v, the policy stops\n%+v", seed, plan, added, in)
			}
			if added == nil {
				break
			}
			w.add(added)
			plan = append(plan, added...)
		}
		if got := Starting(in); !slices.Equal(got, plan) {
			t.Fatalf("seed %d: Starting gives %v, step by step %v", seed, got, plan)
		}
	}
	t.Logf("%d sets added, %d of more than one upgrade, %d upgrades before one higher up", sets, larger, onward)
	if larger < 100 || onward < 10 {
		t.Fatal("too few cases of the kind this test is for")
	}
}

// step is what the walk adds next, as run takes it; nil when the policy stops.
func step(w *walk) []Upgrade {
	for {
		if u, ok := w.nextSingle(); ok {
			return []Upgrade{u}
		}
		if !w.walkAgain() {
			w.cursor = candidate{}
			return w.nextSet()
		}
	}
}

func TestSetsAreExactlyTheSmallestOnes(t *testing.T) {
	asked, several := 0, 0
	for seed := range uint64(trials) {
		r := rand.New(rand.NewPCG(seed, 2))
		in := random(r)
		// A plan already under way: a random stretch of the policy's.
		start := Starting(in)
		d := NewDraft(in)
		w := newWalk(d)
		var plan []Upgrade
		for stop := r.IntN(len(start) + 1); len(plan) < stop; {
			added := step(w)
			w.add(added)
			plan = append(plan, added...)
		}
		fresh := NewDraft(in)
		if len(plan) > 0 {
			for _, u := range plan {
				fresh.Add([]Upgrade{u})
			}
		}
		for dep := range in.Deployments {
			for _, running := range in.Deployments[dep].Running {
				p := running.Package
				for release := range in.Packages[p].Releases {
					u := Upgrade{dep, p, release}
					var want [][]Upgrade
					if release > running.Release && !slices.ContainsFunc(plan, func(v Upgrade) bool {
						return v.Deployment == dep && v.Package == p
					}) {
						want = additions(in, plan, dep, func(v Upgrade) bool { return v == u })
					}
					got := fresh.Sets(dep, p, release, 1000)
					asked++
					if len(want) > 1 {
						several++
					}
					if len(got) != len(want) || slices.ContainsFunc(want, func(s []Upgrade) bool {
						return !slices.ContainsFunc(got, func(g []Upgrade) bool { return same(g, s) })
					}) {
						t.Fatalf("seed %d after %v, %v: got %v, want %v\n%+v", seed, plan, u, got, want, in)
					}
					for i, s := range got {
						if !fresh.Allows(s) {
							t.Fatalf("seed %d: Allows refuses %v", seed, s)
						}
						if i > 0 && (len(s) < len(got[i-1]) || len(s) == len(got[i-1]) && fresh.Cost(s) < fresh.Cost(got[i-1])) {
							t.Fatalf("seed %d: out of order %v", seed, got)
						}
					}
					if few := fresh.Sets(dep, p, release, 1); len(want) > 0 {
						size, slots := shortest(in, plan, want)
						if len(few) != 1 || len(few[0]) != size || fresh.Cost(few[0]) != slots {
							t.Fatalf("seed %d: one set asked, got %v, want size %d and %d slots", seed, few, size, slots)
						}
					}
				}
			}
		}
	}
	t.Logf("%d questions, %d with several sets", asked, several)
}

func TestSettle(t *testing.T) {
	kept, dropped := 0, 0
	for seed := range uint64(trials) {
		r := rand.New(rand.NewPCG(seed, 3))
		in := random(r)
		var proposed []Upgrade
		for d := range in.Deployments {
			for _, running := range in.Deployments[d].Running {
				if n := len(in.Packages[running.Package].Releases); r.IntN(2) == 0 {
					proposed = append(proposed, Upgrade{d, running.Package, r.IntN(n)})
				}
			}
		}
		if r.IntN(3) == 0 {
			in.Slots = 30
		}
		r.Shuffle(len(proposed), func(i, j int) { proposed[i], proposed[j] = proposed[j], proposed[i] })
		plan, faults := Settle(in, proposed)
		if !lawful(in, plan) {
			t.Fatalf("seed %d: unlawful %v from %v\n%+v", seed, plan, proposed, in)
		}
		if slotsOf(in, plan) < in.Slots {
			for d := range in.Deployments {
				for _, e := range exposures(in, plan) {
					if e.d != d {
						continue
					}
					if s := additions(in, plan, d, func(u Upgrade) bool { return closes(in, e, u) }); len(s) > 0 {
						t.Fatalf("seed %d: rule 4: %v could join %v\n%+v", seed, s[0], plan, in)
					}
				}
			}
		}
		if (len(faults) == 0) != slices.Equal(plan, proposed) {
			t.Fatalf("seed %d: %v became %v with faults %v", seed, proposed, plan, faults)
		}
		if len(faults) == 0 {
			kept++
		}
		again, faults := Settle(in, plan)
		if len(faults) != 0 || !slices.Equal(again, plan) {
			t.Fatalf("seed %d: a lawful plan was changed: %v to %v, %v", seed, plan, again, faults)
		}
		// With slots to spare, of each deployment's upgrades as many stay as can.
		if in.Slots < 30 {
			continue
		}
		for d := range in.Deployments {
			var fine []Upgrade
			for _, u := range proposed {
				if running, _ := runningOf(in, d, u.Package); u.Deployment == d && u.Release > running.Release &&
					in.Deployments[d].OpenOn(in.Day) && !in.Packages[u.Package].Releases[u.Release].Yanked {
					fine = append(fine, u)
				}
			}
			best := 0
			for mask := range 1 << len(fine) {
				var sub []Upgrade
				for i, u := range fine {
					if mask&(1<<i) != 0 {
						sub = append(sub, u)
					}
				}
				if consistent(in, sub) {
					best = max(best, len(sub))
				}
			}
			stayed := 0
			for _, u := range fine {
				if slices.Contains(plan, u) {
					stayed++
				}
			}
			if stayed < best {
				t.Fatalf("seed %d: kept %d of %v, %d can stay\n%+v", seed, stayed, fine, best, in)
			}
			if best < len(fine) {
				dropped++
			}
		}
	}
	t.Logf("%d proposals came back as they were, %d deployments lost upgrades", kept, dropped)
}
