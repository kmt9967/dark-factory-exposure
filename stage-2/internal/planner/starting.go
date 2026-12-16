package planner

import (
	"cmp"
	"slices"
)

// startingPlan is the starting policy of the specification: exposures by weight, each closed by
// the oldest release that does it and still fits the slots. It is the reference the planner is
// measured against and the fallback when anything else fails.
//
// The policy ranks exposures and skips a pair that already has an upgrade. While a slot is free
// every release fits, so a pair's rank is that of its heaviest exposure that can be closed, and
// ranking pairs instead of exposures gives the same plan with a small sort. Once the slots are
// used up, what is on the plan stays fixed and only joining it is free (join).
func startingPlan(in *Input, newest [][]int) []Upgrade {
	pairs := rankPairs(in, newest)
	plan, slots := []Upgrade{}, countSlots(in.Packages)
	for i, p := range pairs {
		if slots.used >= in.Slots {
			return join(in, plan, pairs[i:])
		}
		target := oldestOutside(&in.Packages[p.pkg], p.advisory, p.running.Release)
		slots.add(p.pkg, target)
		plan = append(plan, Upgrade{p.deployment, p.pkg, target})
	}
	return plan
}

// rankedPair is a pair that can be upgraded today, with its heaviest exposure that a release closes.
type rankedPair struct {
	deployment, pkg, advisory int
	running                   *Running
	weight                    int64
}

// rankPairs lists the pairs in the order in which the policy comes to them.
func rankPairs(in *Input, newest [][]int) []rankedPair {
	possible := 0
	for d := range in.Deployments {
		possible += len(in.Deployments[d].Running)
	}
	pairs := make([]rankedPair, 0, possible)
	for d := range in.Deployments {
		if !in.Deployments[d].openOn(in.Day) {
			continue
		}
		for r := range in.Deployments[d].Running {
			running := &in.Deployments[d].Running[r]
			if a, w := heaviest(in, d, running, newest[running.Package]); a >= 0 {
				pairs = append(pairs, rankedPair{d, running.Package, a, running, w})
			}
		}
	}
	slices.SortFunc(pairs, func(a, b rankedPair) int {
		if a.weight != b.weight {
			return cmp.Compare(b.weight, a.weight)
		}
		if a.deployment != b.deployment {
			return cmp.Compare(a.deployment, b.deployment)
		}
		return cmp.Compare(in.Packages[a.pkg].Advisories[a.advisory].ID,
			in.Packages[b.pkg].Advisories[b.advisory].ID)
	})
	return pairs
}

// heaviest returns the first of the pair's exposures in the policy's order that a release closes,
// and its weight; -1 when there is none. newest[a] is the newest such release for advisory a.
func heaviest(in *Input, d int, running *Running, newest []int) (advisory int, heaviest int64) {
	advisories := in.Packages[running.Package].Advisories
	advisory, heaviest = -1, -1
	for _, o := range running.Open {
		if newest[o.Advisory] <= running.Release {
			continue
		}
		w := weight(in.Deployments[d].Criticality, &advisories[o.Advisory], o.FixBy, in.Day)
		if w > heaviest || w == heaviest && advisories[o.Advisory].ID < advisories[advisory].ID {
			advisory, heaviest = o.Advisory, w
		}
	}
	return advisory, heaviest
}

// oldestOutside is the oldest release newer than running that a plan may move to and that lies
// outside the advisory. There must be one.
func oldestOutside(pkg *Package, advisory, running int) int {
	target := running + 1
	for pkg.Advisories[advisory].Inside[target] || pkg.Releases[target].Yanked {
		target++
	}
	return target
}

// join adds to a full plan the pairs that can close an exposure by moving to a release of a
// shared package that is already on it.
func join(in *Input, plan []Upgrade, pairs []rankedPair) []Upgrade {
	// The packages as a full plan leaves them: every release not on it counts as yanked.
	joined := make([]Package, len(in.Packages))
	for _, u := range plan {
		pkg := &in.Packages[u.Package]
		if !pkg.Shared {
			continue
		}
		if joined[u.Package].Releases == nil {
			joined[u.Package] = Package{Releases: make([]Release, len(pkg.Releases)),
				Advisories: pkg.Advisories}
			for i := range pkg.Releases {
				joined[u.Package].Releases[i].Yanked = true
			}
		}
		joined[u.Package].Releases[u.Release].Yanked = false
	}
	newest := newestOutside(joined)
	for _, p := range pairs {
		if joined[p.pkg].Releases == nil {
			continue
		}
		if a, _ := heaviest(in, p.deployment, p.running, newest[p.pkg]); a >= 0 {
			target := oldestOutside(&joined[p.pkg], a, p.running.Release)
			plan = append(plan, Upgrade{p.deployment, p.pkg, target})
		}
	}
	return plan
}
