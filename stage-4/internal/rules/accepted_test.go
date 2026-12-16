package rules

import (
	"slices"
	"testing"
)

func TestAnAcceptedExposureIsNotAskedFor(t *testing.T) {
	always := [7]bool{true, true, true, true, true, true, true}
	in := &Input{
		Day: 7, Slots: 1, Memory: NewMemory(),
		Packages: []Package{{Name: "libz", Releases: []Release{{}, {}}, Advisories: []Advisory{
			{ID: "A-1", Severity: 90, Exploited: -1, Inside: []bool{true, false}}}}},
		Deployments: []Deployment{{ID: "web", Criticality: 3, Windows: always,
			Running: []Running{{Package: 0, Open: []Open{{Advisory: 0, FixBy: 14, AcceptedUntil: 7}}}}}},
	}
	closing := []Upgrade{{0, 0, 1}}
	for name, propose := range map[string]func(*Input) []Upgrade{"Starting": Starting, "Quick": Quick} {
		if got := propose(in); len(got) != 0 {
			t.Errorf("%s on the last accepted day: %v, want nothing", name, got)
		}
	}
	if got, faults := Settle(in, nil); len(got) != 0 || len(faults) != 0 {
		t.Errorf("a free slot on the last accepted day: %v with %v", got, faults)
	}
	if got, faults := Settle(in, closing); !slices.Equal(got, closing) || len(faults) != 0 {
		t.Errorf("an upgrade nobody asked for is still allowed: %v with %v", got, faults)
	}

	// The next day nothing has changed but the day, and what was kept for the last one must
	// not answer for it.
	in.Day = 8
	if got := Quick(in); !slices.Equal(got, closing) {
		t.Errorf("Quick the day after: %v, want %v", got, closing)
	}
	in.proven = nil
	if got := Starting(in); !slices.Equal(got, closing) {
		t.Errorf("Starting the day after: %v, want %v", got, closing)
	}
	// An acceptance laid on it today takes it off again.
	in.Deployments[0].Running[0].Open[0].AcceptedUntil = 8
	if got := Quick(in); len(got) != 0 {
		t.Errorf("Quick once it is accepted again: %v, want nothing", got)
	}
}
