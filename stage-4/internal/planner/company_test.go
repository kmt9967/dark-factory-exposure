package planner

import (
	"testing"

	"exposure/internal/rules"
)

// libInput has a deployment that runs app and lib. Two newer releases of app close its exposure;
// lib has had an advisory every few days. newest is what the newest app requires.
func libInput(newest rules.Requirement) *Input {
	in := &Input{Day: 40, Slots: 1, Packages: []Package{
		{Name: "app", Releases: []Release{{}, {Day: 30}, {Day: 30, Requires: []rules.Requirement{newest}}},
			Advisories: []Advisory{{ID: "A", Severity: 95, Likelihood: 500, Published: 35,
				Exploited: -1, Inside: []bool{true, false, false}}}},
		{Name: "lib", Releases: []Release{{Day: 39}}}}}
	for day := int64(1); day < 40; day += 4 {
		in.Packages[1].Advisories = append(in.Packages[1].Advisories, Advisory{
			ID: "L" + string(rune('a'+day)), Severity: 60, Likelihood: 300, Published: day,
			Exploited: -1, Inside: []bool{false}})
	}
	in.Deployments = []Deployment{{ID: "d", Criticality: 3,
		Windows: [7]bool{true, true, true, true, true, true, true},
		Running: []Running{{Package: 0, Open: []Open{{Advisory: 0, Opened: 35, FixBy: 42, AcceptedUntil: -1}}},
			{Package: 1}}}}
	return in
}

func TestAReleaseThatWillHoldOthersBackIsAvoided(t *testing.T) {
	for _, c := range []struct {
		name   string
		newest rules.Requirement
		want   int
	}{
		{"accepts every later lib", rules.Requirement{Package: 1, From: 0, To: 1}, 2},
		{"accepts only today's lib", rules.Requirement{Package: 1, From: 0, To: 1, Capped: true}, 1},
	} {
		plan := Plan(libInput(c.newest))
		if len(plan) != 1 || plan[0].Package != 0 || plan[0].Release != c.want {
			t.Errorf("%s: plan %v, want app moved to release %d", c.name, plan, c.want)
		}
	}
}

func TestPackagesHeldBackAreCounted(t *testing.T) {
	in := bundleInput(3, 1)
	newest := newestOutside(in.Packages)
	o := learn(in)
	packages := listPairs(in, newest)
	for p := range packages {
		packages[p].future = o.newFuture(in, p, 1)
	}
	meetRequirements(in, o, packages)
	for p, want := range []int{0, 2, 0} { // api and worker both stop below the next libz
		if got := packages[p].pairs[0].heldBack; got != want {
			t.Errorf("%s is held back by %d packages, want %d", in.Packages[p].Name, got, want)
		}
	}
}
