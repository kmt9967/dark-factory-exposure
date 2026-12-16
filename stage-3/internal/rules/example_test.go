package rules

import (
	"slices"
	"testing"
)

// The example of the stage 3 specification: api and worker hold libz below 1.1.0, so the
// advisory on it closes only when all three move together, and libz 2.0.0 would break worker.
func TestThreeUpgradesThatOnlyWorkTogether(t *testing.T) {
	below := []Requirement{{Package: 0, From: 0, To: 1}}
	in := &Input{
		Day: 7, Slots: 3,
		Packages: []Package{
			{Name: "libz", Releases: []Release{{}, {}, {}}, Advisories: []Advisory{
				{ID: "A-1", Severity: 90, Exploited: -1, Inside: []bool{true, false, false}}}},
			{Name: "api", Releases: []Release{{Requires: below},
				{Requires: []Requirement{{Package: 0, From: 1, To: 3}}}}},
			{Name: "worker", Releases: []Release{{Requires: below},
				{Requires: []Requirement{{Package: 0, From: 1, To: 2}}}}},
		},
		Deployments: []Deployment{{ID: "web", Criticality: 3, Windows: [7]bool{true, true, true, true, true, true, true},
			Running: []Running{{Package: 0, Open: []Open{{Advisory: 0, FixBy: 14}}}, {Package: 1}, {Package: 2}}}},
	}
	all := []Upgrade{{0, 0, 1}, {0, 1, 1}, {0, 2, 1}}
	if got := Starting(in); !slices.Equal(got, all) {
		t.Errorf("with three slots: %v, want %v", got, all)
	}
	if got, faults := Settle(in, nil); !slices.Equal(got, all) || len(faults) != 3 {
		t.Errorf("an empty proposal: %v with %v", got, faults)
	}
	if got, faults := Settle(in, all[:1]); !slices.Equal(got, all) || len(faults) == 0 {
		t.Errorf("libz alone: %v with %v", got, faults)
	}
	in.Slots = 2
	if got := Starting(in); len(got) != 0 {
		t.Errorf("with two slots: %v, want none", got)
	}
}
