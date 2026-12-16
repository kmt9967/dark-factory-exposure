package planner

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"

	"exposure/internal/rules"
)

// randomInput makes a small, often strange input: packages without releases, advisories that
// nothing fixes, disjoint ranges, deployments that run nothing.
func randomInput(rng *rand.Rand) *Input {
	in := &Input{Day: int64(rng.Intn(200)), Slots: []int{0, 1, 3, 12, 1000}[rng.Intn(5)],
		Quick: rng.Intn(2) == 0}
	for p := 0; p < 1+rng.Intn(6); p++ {
		pkg := Package{Name: string(rune('a' + p)), Shared: rng.Intn(3) > 0}
		for i := rng.Intn(8); i > 0; i-- {
			pkg.Releases = append(pkg.Releases, Release{
				Day: int64(rng.Intn(int(in.Day) + 1)), Yanked: rng.Intn(5) == 0})
		}
		for a := rng.Intn(6); a > 0; a-- {
			adv := Advisory{ID: string(rune('A'+rng.Intn(26))) + string(rune('0'+a)),
				Severity: rng.Intn(101), Likelihood: rng.Intn(1001),
				Published: int64(rng.Intn(int(in.Day) + 1)), Exploited: -1,
				Inside: make([]bool, len(pkg.Releases))}
			if rng.Intn(3) == 0 {
				adv.Exploited = adv.Published + int64(rng.Intn(int(in.Day-adv.Published)+1))
			}
			share := rng.Float64() * 1.2
			for i := range adv.Inside {
				adv.Inside[i] = rng.Float64() < share
			}
			pkg.Advisories = append(pkg.Advisories, adv)
		}
		in.Packages = append(in.Packages, pkg)
	}
	requireAtRandom(rng, in)
	for d := 0; d < rng.Intn(12); d++ {
		dep := Deployment{ID: string(rune('a' + d)), Criticality: 1 + rng.Intn(5)}
		for w := range dep.Windows {
			dep.Windows[w] = rng.Intn(2) == 0
		}
		if rng.Intn(3) == 0 {
			from := in.Day + int64(rng.Intn(4)) - 1
			dep.Frozen = []Span{{From: from, Until: from + int64(rng.Intn(3)) + 1}}
		}
		for p := range in.Packages {
			pkg := &in.Packages[p]
			if len(pkg.Releases) == 0 || rng.Intn(3) == 0 {
				continue
			}
			run := Running{Package: p, Release: rng.Intn(len(pkg.Releases))}
			for a := range pkg.Advisories {
				if pkg.Advisories[a].Inside[run.Release] {
					opened := pkg.Advisories[a].Published
					run.Open = append(run.Open, Open{Advisory: a, Opened: opened, FixBy: opened + 30, AcceptedUntil: -1})
				}
			}
			dep.Running = append(dep.Running, run)
		}
		in.Deployments = append(in.Deployments, dep)
	}
	tellAtRandom(rng, in)
	return in
}

// tellAtRandom adds teams, accepted risk, late scans and plans of the last days.
func tellAtRandom(rng *rand.Rand, in *Input) {
	for lag := range in.ScanLags {
		in.ScanLags[lag] = rng.Intn(40)
	}
	for d := range in.Deployments {
		dep := &in.Deployments[d]
		dep.Team, dep.LastScan = rng.Intn(3), in.Day-int64(rng.Intn(20))
		for r := range dep.Running {
			for o := range dep.Running[r].Open {
				if rng.Intn(3) == 0 {
					dep.Running[r].Open[o].AcceptedUntil = in.Day + int64(rng.Intn(60)) - 20
				}
			}
		}
	}
	for ago := int64(rng.Intn(15)); ago > 0 && len(in.Deployments) > 0; ago-- {
		plan := rules.DayPlan{Day: in.Day - ago}
		for n := rng.Intn(6); n > 0; n-- {
			if p := rng.Intn(len(in.Packages)); len(in.Packages[p].Releases) > 0 {
				plan.Upgrades = append(plan.Upgrades, Upgrade{Deployment: rng.Intn(len(in.Deployments)),
					Package: p, Release: rng.Intn(len(in.Packages[p].Releases))})
			}
		}
		in.Recent = append(in.Recent, plan)
	}
}

// requireAtRandom gives some releases requirements, also ones that never hold.
func requireAtRandom(rng *rand.Rand, in *Input) {
	for p := range in.Packages {
		for r := range in.Packages[p].Releases {
			for q := range in.Packages {
				if q == p || in.Packages[q].Shared != in.Packages[p].Shared || rng.Intn(3) > 0 {
					continue
				}
				from := rng.Intn(len(in.Packages[q].Releases) + 1)
				need := rules.Requirement{Package: q, From: from,
					To: from + rng.Intn(len(in.Packages[q].Releases)+1-from)}
				if rng.Intn(20) == 0 {
					need = rules.Requirement{Package: -1}
				}
				requires := &in.Packages[p].Releases[r].Requires
				*requires = append(*requires, need)
			}
		}
	}
}

func TestPlanFollowsTheRulesOnStrangeInputs(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		in := randomInput(rng)
		plan := Plan(in)
		if plan == nil {
			t.Fatal("an empty plan must be an empty list, not nil")
		}
		settled, faults := rules.Settle(in, plan)
		if len(settled) < len(plan) || !slices.Equal(settled[:len(plan)], plan) {
			t.Fatalf("input %d: plan %v does not stand: %v", i, plan, faults)
		}
		if again := Plan(in); !reflect.DeepEqual(plan, again) {
			t.Fatalf("input %d: two plans for one input: %v and %v", i, plan, again)
		}
	}
}
