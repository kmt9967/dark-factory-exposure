package planner

import "sort"

// candidate is one upgrade that rule 3 allows.
type candidate struct {
	deployment, pkg int
	running         *Running
	closes          bool // it can close an open exposure
	target          int
	value           float64 // loss avoided by upgrading today
}

// nearDays is the span over which the quick index averages an exposure's weight, so that weight
// about to grow counts before it does.
const nearDays = 7

// quickCandidates lists the pairs that can be upgraded today, best first by a closed formula.
// With idle it lists, after them, the pairs whose upgrade closes nothing today.
func quickCandidates(in *Input, o *outlook, newest [][]int, idle bool) []candidate {
	var all []candidate
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		if !inWindow(deployment, in.Day) {
			continue
		}
		// Passing over a deployment that has few windows costs more days.
		wait := 1 + 0.1*float64(daysToNextWindow(deployment, in.Day)-1)
		for r := range deployment.Running {
			running := &deployment.Running[r]
			pkg := &in.Packages[running.Package]
			c := candidate{deployment: d, pkg: running.Package, running: running,
				closes: closable(running, newest[running.Package]),
				target: len(pkg.Releases) - 1}
			if !c.closes && (!idle || running.Release == c.target) {
				continue
			}
			if c.closes {
				c.target = closingTarget(pkg, running, newest[running.Package])
			}
			saved := 0.0
			for _, open := range running.Open {
				if a := &pkg.Advisories[open.Advisory]; !a.Inside[c.target] {
					saved += o.nearWeight(a, open.FixBy, in.Day)
				}
			}
			c.value = float64(deployment.Criticality) * wait *
				restartValue(saved, o.advisoryRate[c.pkg]*o.hit[0], o.meanWeight)
			all = append(all, c)
		}
	}
	sortCandidates(all)
	return all
}

// sortCandidates puts the most valuable first, those that close an exposure before the others.
// The order of equals is that of the input, so a plan is deterministic.
func sortCandidates(all []candidate) {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].closes != all[j].closes {
			return all[i].closes
		}
		return all[i].value > all[j].value
	})
}

// daysToNextWindow is the number of days until the deployment's next window after day.
func daysToNextWindow(d *Deployment, day int64) int {
	wait := 1
	for wait < 7 && !d.Windows[(day+int64(wait))%7] {
		wait++
	}
	return wait
}

// closingTarget is the newest release that closes one of the pair's exposures.
func closingTarget(pkg *Package, running *Running, newest []int) int {
	target := -1
	for _, open := range running.Open {
		target = max(target, newest[open.Advisory])
	}
	return target
}

// nearWeight is an open exposure's mean expected weight over the next days, for criticality 1.
func (o *outlook) nearWeight(a *Advisory, fixBy, day int64) float64 {
	w := float64(a.Severity)
	if a.Exploited >= 0 {
		w *= exploitedFactor
	} else if a.Likelihood > 0 {
		w *= o.expectedFactor(float64(a.Likelihood), float64(day-a.Published), nearDays/2)
	}
	onTime := min(max(fixBy-day+1, 0), nearDays)
	return w * float64(onTime+overdueFactor*(nearDays-onTime)) / nearDays
}

// restartValue is what an upgrade is worth that removes weight now while new advisories, each
// of the given size, arrive at rate a day. The upgrade gains the difference between today's
// weight and what has built up again, until that is as much as today: from then on the pair
// would have been upgraded anyway. The quarter may end on any day.
func restartValue(weight, rate, size float64) float64 {
	all := rate + 1.0/meanRemaining
	value, share := 0.0, 1/all
	for i := 0; weight > 0 && i < 100; i++ {
		value += weight * share
		weight -= size
		share *= rate / all
	}
	return value
}
