package planner

import (
	"cmp"
	"slices"
)

// startingPlan is the starting policy of specification §14: exposures by weight, each closed by
// the oldest release that does it. It is the reference the planner is measured against and the
// fallback when anything else fails.
//
// The policy ranks exposures and skips a pair that already has an upgrade, so a pair's rank is
// that of its heaviest exposure. Ranking pairs instead of exposures gives the same plan and
// keeps the sort small.
func startingPlan(in *Input, newest [][]int) []Upgrade {
	type pair struct {
		deployment, pkg, release, advisory int
		weight                             int64
	}
	possible := 0
	for d := range in.Deployments {
		possible += len(in.Deployments[d].Running)
	}
	pairs := make([]pair, 0, possible)
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		if !inWindow(deployment, in.Day) {
			continue
		}
		for _, running := range deployment.Running {
			advisories := in.Packages[running.Package].Advisories
			best := pair{d, running.Package, running.Release, -1, -1}
			for _, o := range running.Open {
				if newest[running.Package][o.Advisory] <= running.Release {
					continue
				}
				w := weight(deployment.Criticality, &advisories[o.Advisory], o.FixBy, in.Day)
				if w > best.weight ||
					w == best.weight && advisories[o.Advisory].ID < advisories[best.advisory].ID {
					best.weight, best.advisory = w, o.Advisory
				}
			}
			if best.advisory >= 0 {
				pairs = append(pairs, best)
			}
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if a.weight != b.weight {
			return cmp.Compare(b.weight, a.weight)
		}
		if a.deployment != b.deployment {
			return cmp.Compare(a.deployment, b.deployment)
		}
		return cmp.Compare(in.Packages[a.pkg].Advisories[a.advisory].ID,
			in.Packages[b.pkg].Advisories[b.advisory].ID)
	})
	plan := []Upgrade{}
	for _, p := range pairs {
		if len(plan) >= in.Slots {
			break
		}
		target := p.release + 1
		for in.Packages[p.pkg].Advisories[p.advisory].Inside[target] {
			target++
		}
		plan = append(plan, Upgrade{p.deployment, p.pkg, target})
	}
	return plan
}
