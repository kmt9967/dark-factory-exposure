package planner

import (
	"math/rand"
	"reflect"
	"testing"
)

// randomInput makes a small, often strange input: packages without releases, advisories that
// nothing fixes, disjoint ranges, deployments that run nothing.
func randomInput(rng *rand.Rand) *Input {
	in := &Input{Day: int64(rng.Intn(200)), Slots: []int{0, 1, 3, 12, 1000}[rng.Intn(5)],
		Quick: rng.Intn(2) == 0}
	for p := 0; p < 1+rng.Intn(6); p++ {
		pkg := Package{Name: string(rune('a' + p))}
		for i := rng.Intn(8); i > 0; i-- {
			pkg.Releases = append(pkg.Releases, Release{Day: int64(rng.Intn(int(in.Day) + 1))})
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
	for d := 0; d < rng.Intn(12); d++ {
		dep := Deployment{ID: string(rune('a' + d)), Criticality: 1 + rng.Intn(5)}
		for w := range dep.Windows {
			dep.Windows[w] = rng.Intn(2) == 0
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
					run.Open = append(run.Open, Open{a, opened, opened + 30})
				}
			}
			dep.Running = append(dep.Running, run)
		}
		in.Deployments = append(in.Deployments, dep)
	}
	return in
}

func TestPlanFollowsTheRulesOnStrangeInputs(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		in := randomInput(rng)
		plan := Plan(in)
		if plan == nil {
			t.Fatal("an empty plan must be an empty list, not nil")
		}
		newest := newestOutside(in.Packages)
		if !legal(in, newest, plan) {
			t.Fatalf("input %d: plan %v breaks a rule", i, plan)
		}
		if again := Plan(in); !reflect.DeepEqual(plan, again) {
			t.Fatalf("input %d: two plans for one input: %v and %v", i, plan, again)
		}
		if !legal(in, newest, startingPlan(in, newest)) {
			t.Fatalf("input %d: the starting policy breaks a rule", i)
		}
	}
}

func TestLegalRefusesEachBrokenRule(t *testing.T) {
	in := &Input{Day: 1, Slots: 1,
		Packages: []Package{{Name: "a", Releases: make([]Release, 3), Advisories: []Advisory{
			{ID: "A", Severity: 50, Exploited: -1, Inside: []bool{true, true, false}}}}},
		Deployments: []Deployment{
			{ID: "d1", Criticality: 1, Windows: [7]bool{1: true},
				Running: []Running{{Package: 0, Release: 0, Open: []Open{{0, 0, 90}}}}},
			{ID: "d2", Criticality: 1, Windows: [7]bool{2: true},
				Running: []Running{{Package: 0, Release: 0, Open: []Open{{0, 0, 90}}}}},
			{ID: "d3", Criticality: 1, Windows: [7]bool{1: true}}}}
	newest := newestOutside(in.Packages)
	cases := []struct {
		name string
		plan []Upgrade
		want bool
	}{
		{"closes the exposure", []Upgrade{{0, 0, 2}}, true},
		{"leaves a slot free that could close one", nil, false},
		{"outside the windows", []Upgrade{{1, 0, 2}}, false},
		{"not newer", []Upgrade{{0, 0, 0}}, false},
		{"not released", []Upgrade{{0, 0, 3}}, false},
		{"package not run", []Upgrade{{2, 0, 2}}, false},
		{"more than the slots", []Upgrade{{0, 0, 2}, {2, 0, 2}}, false},
	}
	for _, c := range cases {
		if got := legal(in, newest, c.plan); got != c.want {
			t.Errorf("%s: legal = %v, want %v", c.name, got, c.want)
		}
	}
	in.Slots = 2
	if legal(in, newest, []Upgrade{{0, 0, 1}, {0, 0, 2}}) {
		t.Error("one pair upgraded twice: legal = true, want false")
	}
}
