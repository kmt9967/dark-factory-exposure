package planner

import "math"

// A requirement makes an upgrade cost more than its slot: the packages that require the upgraded
// one and do not accept its new version have to come along. This matters twice for what an
// upgrade today is worth. A package held back today needs company on any later day as well. And
// a release whose own requirements have an upper end will hold back what it requires, as soon
// as that needs its next fix.

const (
	// company is the part of a slot that an upgrade costs which comes along: it often gains
	// something by itself.
	company = 0.5
	// later is the day whose prices stand for the upgrades to come: the same day of the week as
	// today, so that the same deployments share its slots.
	later = 14
)

// meetRequirements works out what the requirements of its deployment mean for every pair.
func meetRequirements(in *Input, o *outlook, packages []judged) {
	need := make([]float64, len(in.Packages)) // the chance that a package needs an upgrade in time
	for p := range need {
		need[p] = 1 - math.Exp(-o.advisoryRate[p]*meanRemaining)
	}
	next := make([]int, len(in.Packages)) // by package: its first pair not seen yet
	here := make([]*pair, len(in.Packages))
	runs := make([]int, len(in.Packages)) // the last deployment seen to run it, plus one
	for d := range in.Deployments {
		running := in.Deployments[d].Running
		for _, r := range running {
			p := r.Package
			runs[p], here[p] = d+1, nil
			if i := next[p]; i < len(packages[p].pairs) && packages[p].pairs[i].deployment == d {
				here[p] = &packages[p].pairs[i]
				next[p]++
			}
		}
		// holds is how many upgrades the requirements of a release are expected to hold back.
		holds := func(release *Release) (sum float64) {
			for _, q := range release.Requires {
				if q.Capped && q.Package >= 0 && runs[q.Package] == d+1 {
					sum += need[q.Package]
				}
			}
			return sum
		}
		for _, r := range running {
			releases := in.Packages[r.Package].Releases
			for _, q := range releases[r.Release].Requires {
				if q.Package >= 0 && runs[q.Package] == d+1 && here[q.Package] != nil {
					if targets := packages[q.Package].future.targets; targets[len(targets)-1] >= q.To {
						here[q.Package].heldBack++
					}
				}
			}
			if q := here[r.Package]; q != nil {
				now := holds(&releases[r.Release])
				for t, target := range packages[r.Package].future.targets {
					if target > r.Release {
						q.freed[t] = now - holds(&releases[target])
					}
				}
			}
		}
	}
}
