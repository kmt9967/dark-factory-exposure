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

// choose returns the plan that spends the slots best.
func choose(in *Input, newest [][]int, packages []judged) []Upgrade {
	chosen, _ := fillSlots(in, packages)
	plan, slots := []Upgrade{}, countSlots(in.Packages)
	for p := range packages {
		for i, t := range chosen[p] {
			if t >= 0 {
				target := packages[p].future.targets[t]
				plan = append(plan, Upgrade{Deployment: packages[p].pairs[i].deployment, Package: p, Release: target})
				slots.add(p, target)
			}
		}
	}
	// Rule 4: when slots are left though nothing more gains, every exposure that can still be
	// closed is, by the newest release that does it.
	for p := range packages {
		for i := range packages[p].pairs {
			if slots.used >= in.Slots {
				return plan
			}
			if q := &packages[p].pairs[i]; q.closes && chosen[p][i] < 0 {
				target := closingTarget(q.running, newest[p])
				plan = append(plan, Upgrade{Deployment: q.deployment, Package: p, Release: target})
				slots.add(p, target)
			}
		}
	}
	return plan
}

// fillSlots gives the slots away one by one, each to the move that adds the most value. A second
// release of a shared package counts only for what it adds to the first. It returns the target
// chosen for every pair, -1 for none, and the value of the last slot.
func fillSlots(in *Input, packages []judged) (chosen [][]int, lastSlot float64) {
	chosen = make([][]int, len(packages))
	var plain []move                      // of plain packages, best first
	shared := make([]move, len(packages)) // the best move of each shared package
	for p := range packages {
		pairs := packages[p].pairs
		chosen[p] = make([]int, len(pairs))
		for i := range pairs {
			chosen[p][i] = -1
			if in.Packages[p].Shared {
				continue
			}
			if t := best(&pairs[i].value); pairs[i].value[t] > 0 {
				plain = append(plain, move{p, i, t, pairs[i].value[t]})
			}
		}
		if in.Packages[p].Shared {
			shared[p] = bestShared(p, pairs, chosen[p])
		}
	}
	slices.SortStableFunc(plain, func(a, b move) int { return cmp.Compare(b.value, a.value) })
	for slots := 0; slots < in.Slots; slots++ {
		next := move{}
		for _, m := range shared {
			if m.value > next.value {
				next = m
			}
		}
		if len(plain) > 0 && plain[0].value >= next.value {
			next, plain = plain[0], plain[1:]
			chosen[next.pkg][next.pair] = next.target
			lastSlot = next.value
			continue
		}
		lastSlot = next.value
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
	return chosen, lastSlot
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

// closingTarget is the newest release that closes one of the pair's exposures.
func closingTarget(running *Running, newest []int) int {
	target := -1
	for _, open := range running.Open {
		target = max(target, newest[open.Advisory])
	}
	return target
}
