package rules

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// The largest inputs the specification's volumes allow: 300 deployments of 30 packages each,
// 600 advisories and 180,000 open exposures on the same 30 packages, 1,000 slots, and 3,000
// releases with ten requirements each. The shapes differ in what the requirements ask for.
type shape struct {
	name     string
	packages int // the first 30 are run; the others only fill up the releases
	shared   bool
	alike    bool // all deployments run the same versions
	// requirement returns the i-th of the ten requirements of release r of package p.
	requirement func(rnd *rand.Rand, p, i, r, releases int) Requirement
}

var shapes = []shape{
	{"none", 30, true, false, nil},
	// Any version from an old one on will do: nearly every exposure closes by itself.
	{"loose", 30, true, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		return Requirement{Package: (p + 1 + i) % 30, From: rnd.IntN(3), To: n}
	}},
	{"loose-plain", 30, false, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		return Requirement{Package: (p + 1 + i) % 30, From: rnd.IntN(3), To: n}
	}},
	// Spread over 100 packages, of which a release asks for ten at random.
	{"spread", 100, true, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		return Requirement{Package: (p + 1 + i*7) % 30, From: 0, To: n}
	}},
	// A release needs the next packages to be at least as new: chains, and a cycle round.
	{"chain", 30, true, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		return Requirement{Package: (p + 1 + i) % 30, From: max(r-5, 0), To: n}
	}},
	// A release needs the next package at exactly its own version, or the next but some at
	// no more than a little newer: only all thirty can move, together.
	{"lockstep", 30, true, true, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		if i == 0 {
			return Requirement{Package: (p + 1) % 30, From: r, To: r + 1}
		}
		return Requirement{Package: (p + 1 + i) % 30, From: max(r-20, 0), To: r + 20}
	}},
	{"lockstep-plain", 30, false, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		if i == 0 {
			return Requirement{Package: (p + 1) % 30, From: r, To: r + 1}
		}
		return Requirement{Package: (p + 1 + i) % 30, From: max(r-20, 0), To: r + 20}
	}},
	// Nothing fits: every release asks for more than there is of some package.
	{"stuck", 30, true, false, func(rnd *rand.Rand, p, i, r, n int) Requirement {
		if i == 9 && r > 3 {
			return Requirement{Package: (p + 1 + i) % 30, From: n, To: n + 1}
		}
		return Requirement{Package: (p + 1 + i) % 30, From: 0, To: n}
	}},
}

func worst(s shape) *Input {
	rnd := rand.New(rand.NewPCG(1, 2))
	in := &Input{Day: 100, Slots: 1000}
	releases := 3000 / s.packages
	for p := range s.packages {
		pkg := Package{Name: fmt.Sprintf("package-%03d", p), Shared: s.shared}
		for r := range releases {
			release := Release{Day: int64(r)}
			if s.requirement != nil {
				for i := range 10 {
					release.Requires = append(release.Requires, s.requirement(rnd, p, i, r, releases))
				}
			}
			pkg.Releases = append(pkg.Releases, release)
		}
		if p < 30 {
			for a := range 20 {
				inside := make([]bool, releases)
				for r := range inside {
					inside[r] = r < releases/2+a*releases/50
				}
				pkg.Advisories = append(pkg.Advisories, Advisory{ID: fmt.Sprintf("ADV-%03d-%02d", p, a),
					Severity: 1 + rnd.IntN(100), Exploited: -1, Inside: inside})
			}
		}
		in.Packages = append(in.Packages, pkg)
	}
	for d := range 300 {
		deployment := Deployment{ID: fmt.Sprintf("deployment-%03d", d), Criticality: 1 + d%4,
			Windows: [7]bool{true, true, true, true, true, true, true}}
		at := 0
		if !s.alike {
			at = d % 4
		}
		for p := range 30 {
			running := Running{Package: p, Release: at}
			for a := range 20 {
				running.Open = append(running.Open, Open{Advisory: a, FixBy: int64(90 + rnd.IntN(30))})
			}
			deployment.Running = append(deployment.Running, running)
		}
		in.Deployments = append(in.Deployments, deployment)
	}
	return in
}

func BenchmarkStarting(b *testing.B) {
	for _, s := range shapes {
		in := worst(s)
		b.Run(s.name, func(b *testing.B) {
			for b.Loop() {
				Starting(in)
			}
			d := NewDraft(in)
			for _, u := range Starting(in) {
				d.Add([]Upgrade{u})
			}
			b.ReportMetric(float64(len(d.Upgrades())), "upgrades")
			b.ReportMetric(float64(d.used), "slots")
		})
	}
}

// BenchmarkSettle checks the starting plan, as happens to every plan that is served.
func BenchmarkSettle(b *testing.B) {
	for _, s := range shapes {
		in := worst(s)
		plan := Starting(in)
		b.Run(s.name, func(b *testing.B) {
			added := 0
			for b.Loop() {
				_, faults := Settle(in, plan)
				added = len(faults)
			}
			// Above nought only where the policy ran into its bound on the search.
			b.ReportMetric(float64(added), "added")
		})
	}
}

// Where the bound on the search is reached, the plan still keeps rule 3 and its slots.
func TestTheLargestInputsGiveLawfulPlans(t *testing.T) {
	for _, s := range shapes {
		in := worst(s)
		plan := Starting(in)
		if !lawful(in, plan) {
			t.Errorf("%s: the starting plan of %d upgrades is not lawful", s.name, len(plan))
		}
		if settled, _ := Settle(in, plan); !lawful(in, settled) || !slices.Equal(settled[:len(plan)], plan) {
			t.Errorf("%s: the check did not keep the starting plan", s.name)
		}
	}
}
