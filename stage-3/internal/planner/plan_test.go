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
					run.Open = append(run.Open, Open{Advisory: a, Opened: opened, FixBy: opened + 30})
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
	for i := 0; i < 3000; i++ {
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
	exposed := []Open{{Advisory: 0, Opened: 0, FixBy: 90}}
	in := &Input{Day: 1, Slots: 1,
		Packages: []Package{{Name: "a", Releases: []Release{{}, {}, {}, {Yanked: true}},
			Advisories: []Advisory{{ID: "A", Severity: 50, Exploited: -1,
				Inside: []bool{true, true, false, false}}}}},
		Deployments: []Deployment{
			{ID: "d1", Criticality: 1, Windows: [7]bool{1: true},
				Running: []Running{{Package: 0, Release: 0, Open: exposed}}},
			{ID: "d2", Criticality: 1, Windows: [7]bool{2: true},
				Running: []Running{{Package: 0, Release: 0, Open: exposed}}},
			{ID: "d3", Criticality: 1, Windows: [7]bool{1: true}},
			{ID: "d4", Criticality: 1, Windows: [7]bool{1: true}, Frozen: []Span{{From: 0, Until: 1}},
				Running: []Running{{Package: 0, Release: 0, Open: exposed}}}}}
	newest := newestOutside(in.Packages)
	cases := []struct {
		name string
		plan []Upgrade
		want bool
	}{
		{"closes the exposure", []Upgrade{{Deployment: 0, Package: 0, Release: 2}}, true},
		{"leaves a slot free that could close one", nil, false},
		{"outside the windows", []Upgrade{{Deployment: 1, Package: 0, Release: 2}}, false},
		{"frozen", []Upgrade{{Deployment: 3, Package: 0, Release: 2}}, false},
		{"not newer", []Upgrade{{Deployment: 0, Package: 0, Release: 0}}, false},
		{"yanked", []Upgrade{{Deployment: 0, Package: 0, Release: 3}}, false},
		{"not released", []Upgrade{{Deployment: 0, Package: 0, Release: 4}}, false},
		{"package not run", []Upgrade{{Deployment: 2, Package: 0, Release: 2}}, false},
	}
	for _, c := range cases {
		if got := legal(in, newest, c.plan); got != c.want {
			t.Errorf("%s: legal = %v, want %v", c.name, got, c.want)
		}
	}
	in.Slots = 2
	if legal(in, newest, []Upgrade{{Deployment: 0, Package: 0, Release: 1}, {Deployment: 0, Package: 0, Release: 2}}) {
		t.Error("one pair upgraded twice: legal = true, want false")
	}
}

func TestLegalCountsSlotsByRelease(t *testing.T) {
	runs := []Running{{Package: 0, Release: 0}}
	in := &Input{Slots: 1, Packages: []Package{{Name: "a", Releases: make([]Release, 3)}},
		Deployments: []Deployment{{ID: "d1", Windows: [7]bool{true}, Running: runs},
			{ID: "d2", Windows: [7]bool{true}, Running: runs}}}
	together, apart := []Upgrade{{Deployment: 0, Package: 0, Release: 2}, {Deployment: 1, Package: 0, Release: 2}}, []Upgrade{{Deployment: 0, Package: 0, Release: 2}, {Deployment: 1, Package: 0, Release: 1}}
	for _, c := range []struct {
		shared          bool
		slots           int
		together, apart bool
	}{{true, 1, true, false}, {true, 2, true, true}, {false, 1, false, false}, {false, 2, true, true}} {
		in.Packages[0].Shared, in.Slots = c.shared, c.slots
		if got := legal(in, newestOutside(in.Packages), together); got != c.together {
			t.Errorf("shared %v, %d slots, one release: legal = %v", c.shared, c.slots, got)
		}
		if got := legal(in, newestOutside(in.Packages), apart); got != c.apart {
			t.Errorf("shared %v, %d slots, two releases: legal = %v", c.shared, c.slots, got)
		}
	}
}
