package rules

import (
	"slices"
	"testing"
)

// One slot and three deployments that run a shared package: the release that has the slot goes
// to all of them, but not where a requirement would need a slot more, nor where the exposure is
// accepted.
func TestWhatTakesNoSlotGoesAlong(t *testing.T) {
	always := [7]bool{true, true, true, true, true, true, true}
	runs := func(id string, criticality int, until int64, more ...Running) Deployment {
		open := []Open{{Advisory: 0, FixBy: 14, AcceptedUntil: until}}
		return Deployment{ID: id, Criticality: criticality, Windows: always,
			Running: append([]Running{{Package: 0, Open: open}}, more...)}
	}
	in := &Input{
		Day: 7, Slots: 1,
		Packages: []Package{
			{Name: "libz", Shared: true, Releases: []Release{{}, {}}, Advisories: []Advisory{
				{ID: "A-1", Severity: 90, Exploited: -1, Inside: []bool{true, false}}}},
			// api 0 works only with the old libz; api 1 is a slot of its own.
			{Name: "api", Releases: []Release{{Requires: []Requirement{{Package: 0, From: 0, To: 1}}}, {}}},
		},
		Deployments: []Deployment{
			runs("a", 5, -1), runs("b", 3, -1), runs("c", 2, 7), runs("d", 1, -1, Running{Package: 1}), runs("e", 1, -1),
		},
	}
	want := []Upgrade{{0, 0, 1}, {1, 0, 1}, {4, 0, 1}}
	if got := Quick(in); !slices.Equal(got, want) {
		t.Errorf("Quick: %v, want %v", got, want)
	}
	if got, faults := Settle(in, want[:1]); !slices.Equal(got, want[:1]) || len(faults) != 0 {
		t.Errorf("rule 4 asks for no more than a full plan: %v with %v", got, faults)
	}
}
