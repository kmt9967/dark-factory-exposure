package planner

import (
	"cmp"
	"slices"
)

// move is something a slot can be spent on: one pair of a plain package, or all pairs of a
// shared package that gain by moving to one of its targets.
type move struct {
	pkg, pair int // pair is -1 for a shared package
	target    int
	value     float64
}

// choose fills the slots greedily: each goes to the move that adds the most value. A second
// release of a shared package counts only for what it adds to the first.
func choose(in *Input, newest [][]int, packages []judged) []Upgrade {
	chosen := make([][]int, len(packages)) // the target of each pair, -1 for none
	var moves []move                       // of plain packages, best first
	shared := make([]move, len(packages))  // the best move of each shared package
	for p := range packages {
		pairs := packages[p].pairs
		chosen[p] = make([]int, len(pairs))
		for i := range pairs {
			chosen[p][i] = -1
			if in.Packages[p].Shared {
				continue
			}
			if t := best(&pairs[i].value); pairs[i].value[t] > 0 {
				moves = append(moves, move{p, i, t, pairs[i].value[t]})
			}
		}
		if in.Packages[p].Shared {
			shared[p] = bestShared(p, pairs, chosen[p])
		}
	}
	slices.SortStableFunc(moves, func(a, b move) int { return cmp.Compare(b.value, a.value) })
	slots := 0
	for ; slots < in.Slots; slots++ {
		next := move{}
		for _, m := range shared {
			if m.value > next.value {
				next = m
			}
		}
		if len(moves) > 0 && moves[0].value >= next.value {
			chosen[moves[0].pkg][moves[0].pair] = moves[0].target
			moves = moves[1:]
			continue
		}
		if next.value <= 0 {
			break
		}
		pairs := packages[next.pkg].pairs
		for i := range pairs {
			if pairs[i].gain(next.target, chosen[next.pkg][i]) > 0 {
				chosen[next.pkg][i] = next.target
			}
		}
		shared[next.pkg] = bestShared(next.pkg, pairs, chosen[next.pkg])
	}
	plan := []Upgrade{}
	for p := range packages {
		for i, t := range chosen[p] {
			if t >= 0 {
				plan = append(plan, Upgrade{packages[p].pairs[i].deployment, p, packages[p].targets[t]})
			}
		}
	}
	if slots < in.Slots {
		plan = closeRest(in, newest, packages, chosen, plan)
	}
	return plan
}

// gain is what moving to the target adds to what was chosen before.
func (p *pair) gain(target, before int) float64 {
	if before < 0 {
		return max(0, p.value[target])
	}
	return max(0, p.value[target]-p.value[before])
}

// best is the most valuable target, the newest of equals.
func best(value *[newestTargets]float64) int {
	t := 0
	for i, v := range value {
		if v >= value[t] {
			t = i
		}
	}
	return t
}

// bestShared is the target that adds the most to what was chosen before for a shared package.
func bestShared(p int, pairs []pair, chosen []int) move {
	var gain [newestTargets]float64
	for i := range pairs {
		for t := range gain {
			gain[t] += pairs[i].gain(t, chosen[i])
		}
	}
	t := best(&gain)
	return move{p, -1, t, gain[t]}
}

// closeRest obeys rule 4 when slots are left though nothing more gains: every exposure that can
// still be closed is, by the newest release that does it.
func closeRest(in *Input, newest [][]int, packages []judged, chosen [][]int, plan []Upgrade) []Upgrade {
	slots := countSlots(in.Packages)
	for _, u := range plan {
		slots.add(u.Package, u.Release)
	}
	for p := range packages {
		for i := range packages[p].pairs {
			if slots.used >= in.Slots {
				return plan
			}
			if q := &packages[p].pairs[i]; q.closes && chosen[p][i] < 0 {
				target := closingTarget(q.running, newest[p])
				slots.add(p, target)
				plan = append(plan, Upgrade{q.deployment, p, target})
			}
		}
	}
	return plan
}

// closingTarget is the newest release that closes one of the pair's exposures.
func closingTarget(running *Running, newest []int) int {
	target := -1
	for _, open := range running.Open {
		target = max(target, newest[open.Advisory])
	}
	return target
}
