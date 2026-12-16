package planner

import (
	"fmt"
	"testing"
)

// worst builds an input at the specification's limits (§2): 300 deployments, 3,000 releases and
// 600 advisories spread over used packages, of which every deployment runs up to 30. Every
// deployment is in its windows and every version but the newest few is exposed to every advisory.
func worst(used, slots int, quick bool) *Input {
	in := &Input{Day: 100, Slots: slots, Quick: quick,
		PastSlots: [7]int64{500, 500, 500, 500, 500, 170, 170},
		PastPlans: [7]int{15, 15, 14, 14, 14, 14, 14}}
	for p := 0; p < used; p++ {
		pkg := Package{Name: fmt.Sprintf("p%03d", p)}
		for i := 0; i < 3000/used; i++ {
			pkg.Releases = append(pkg.Releases, Release{Day: int64(i * 100 / (3000 / used))})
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
	for d := 0; d < 300; d++ {
		dep := Deployment{ID: fmt.Sprintf("d%03d", d), Criticality: 1 + d%5}
		for w := range dep.Windows {
			dep.Windows[w] = w == 2 || d>>w&1 == 1 // day 100 is in all of them
		}
		for k := 0; k < min(30, used); k++ {
			p := (d*7 + k) % used
			releases := len(in.Packages[p].Releases)
			run := Running{Package: p, Release: (d * 13) % max(1, releases-4)}
			for a := range in.Packages[p].Advisories {
				if in.Packages[p].Advisories[a].Inside[run.Release] {
					run.Open = append(run.Open, Open{a, 50, int64(80 + a%60)})
				}
			}
			dep.Running = append(dep.Running, run)
		}
		in.Deployments = append(in.Deployments, dep)
	}
	return in
}

// BenchmarkPlan measures the inputs that cost the most: the limit for one plan is 100 ms, with
// Quick 10 ms, on one core.
func BenchmarkPlan(b *testing.B) {
	for _, quick := range []bool{false, true} {
		for _, used := range []int{1, 5, 30, 100} {
			for _, slots := range []int{36, 1000} {
				in := worst(used, slots, quick)
				b.Run(fmt.Sprintf("quick=%v/packages=%d/slots=%d", quick, used, slots),
					func(b *testing.B) {
						for i := 0; i < b.N; i++ {
							Plan(in)
						}
					})
			}
		}
	}
}

func TestPlanFollowsTheRulesAtTheLimits(t *testing.T) {
	for _, quick := range []bool{false, true} {
		for _, used := range []int{1, 5, 30, 100} {
			for _, slots := range []int{0, 36, 1000} {
				in := worst(used, slots, quick)
				if plan := Plan(in); !legal(in, newestOutside(in.Packages), plan) {
					t.Errorf("%d packages, %d slots, quick %v: a rule is broken", used, slots, quick)
				}
			}
		}
	}
}
