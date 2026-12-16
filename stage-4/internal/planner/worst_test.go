package planner

import (
	"fmt"
	"slices"
	"testing"

	"exposure/internal/rules"
)

// How the packages of a worst input require each other.
const (
	none   = "none"
	alike  = "alike"  // ten packages each, all around the newest releases
	chains = "chains" // each the next one, at exactly the same place of its history
)

// worst builds an input at the specification's limits (§2): 300 deployments, 3,000 releases and
// 600 advisories spread over used packages, of which every deployment runs up to 30. Every
// deployment is in its windows and every version but the newest few is exposed to every advisory.
// Every third release is yanked, and a fifth of the deployments wait for a freeze.
func worst(used, slots int, shared bool, requires string) *Input {
	in := &Input{Day: 100, Slots: slots,
		PastSlots: [7]int64{500, 500, 500, 500, 500, 170, 170},
		PastPlans: [7]int{15, 15, 14, 14, 14, 14, 14}}
	for p := 0; p < used; p++ {
		pkg := Package{Name: fmt.Sprintf("p%03d", p), Shared: shared && p%4 != 3}
		for i := 0; i < 3000/used; i++ {
			pkg.Releases = append(pkg.Releases, Release{
				Day: int64(i * 100 / (3000 / used)), Yanked: i%3 == 1})
		}
		for a := 0; a < 600/used; a++ {
			adv := Advisory{ID: fmt.Sprintf("A%03d-%03d", p, a), Severity: 50 + a%50,
				Likelihood: a % 1000, Published: int64(a * 100 / (600 / used)), Exploited: -1,
				Inside: make([]bool, len(pkg.Releases))}
			for i := 0; i < len(adv.Inside)-1-a%3; i++ {
				adv.Inside[i] = true
			}
			pkg.Advisories = append(pkg.Advisories, adv)
		}
		in.Packages = append(in.Packages, pkg)
	}
	switch requires {
	case alike:
		requireEach(in, 10, 5)
	case chains:
		requireEach(in, 1, 1)
	}
	for d := 0; d < 300; d++ {
		dep := Deployment{ID: fmt.Sprintf("d%03d", d), Criticality: 1 + d%5, Team: d % 20, LastScan: 92}
		for w := range dep.Windows {
			dep.Windows[w] = w == 2 || d>>w&1 == 1 // day 100 is in all of them
		}
		if d%5 == 0 {
			dep.Frozen = []Span{{From: int64(101 + d%4), Until: int64(104 + d%4)}}
		}
		for k := 0; k < min(30, used); k++ {
			p := (d*7 + k) % used
			releases := len(in.Packages[p].Releases)
			run := Running{Package: p, Release: (d * 13) % max(1, releases-4)}
			for a := range in.Packages[p].Advisories {
				if in.Packages[p].Advisories[a].Inside[run.Release] {
					run.Open = append(run.Open, Open{Advisory: a, Opened: 50, FixBy: int64(80 + a%60), AcceptedUntil: -1})
				}
			}
			dep.Running = append(dep.Running, run)
		}
		in.Deployments = append(in.Deployments, dep)
	}
	for day := in.Day - recentDays; day < in.Day; day++ { // every plan asked for everything
		plan := rules.DayPlan{Day: day}
		for d := range in.Deployments {
			for _, r := range in.Deployments[d].Running {
				plan.Upgrades = append(plan.Upgrades, Upgrade{Deployment: d, Package: r.Package,
					Release: r.Release + int(day)%2})
			}
		}
		in.Recent = append(in.Recent, plan)
	}
	return in
}

// requireEach makes every release require the next packages, as they were count releases around
// the same place of their history.
func requireEach(in *Input, packages, around int) {
	for p := range in.Packages {
		releases := in.Packages[p].Releases
		for r := range releases {
			for k := 1; k <= min(packages, len(in.Packages)-1); k++ {
				q := (p + k) % len(in.Packages)
				if in.Packages[q].Shared == in.Packages[p].Shared {
					releases[r].Requires = append(releases[r].Requires, rules.Requirement{Package: q,
						From: max(0, r-around+1), To: min(len(releases), r+around)})
				}
			}
		}
	}
}

// eachWorst calls do with every combination of the sizes that may cost the most.
func eachWorst(slots []int, do func(name string, in *Input)) {
	for _, requires := range []string{none, alike, chains} {
		for _, shared := range []bool{false, true} {
			for _, used := range []int{1, 5, 30, 100} {
				for _, n := range slots {
					do(fmt.Sprintf("%s/shared=%v/packages=%d/slots=%d", requires, shared, used, n),
						worst(used, n, shared, requires))
				}
			}
		}
	}
}

// BenchmarkPlan measures the inputs that cost the most: the limit for one plan is 150 ms.
func BenchmarkPlan(b *testing.B) {
	eachWorst([]int{18, 1000}, func(name string, in *Input) {
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				Plan(in)
			}
		})
	})
}

func TestPlanStandsAtTheLimits(t *testing.T) {
	eachWorst([]int{0, 18, 1000}, func(name string, in *Input) {
		plan := Plan(in)
		settled, faults := rules.Settle(in, plan)
		if len(settled) < len(plan) || !slices.Equal(settled[:len(plan)], plan) {
			t.Errorf("%s: %d faults, the first: %s", name, len(faults), faults[0])
		}
	})
}
