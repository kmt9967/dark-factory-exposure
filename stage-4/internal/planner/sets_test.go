package planner

import (
	"reflect"
	"testing"

	"exposure/internal/rules"
)

// bundle is the example of the specification's "Plans": closing the exposure of the library
// takes the one release that both newer clients accept, and both clients with it.
func bundleInput(slots, deployments int) *Input {
	in := &Input{Day: 10, Slots: slots, Packages: []Package{
		{Name: "api", Shared: true, Releases: []Release{
			{Requires: []rules.Requirement{{Package: 1, From: 0, To: 1}}},
			{Requires: []rules.Requirement{{Package: 1, From: 1, To: 3}}}}},
		{Name: "libz", Shared: true, Releases: make([]Release, 3), Advisories: []Advisory{
			{ID: "A", Severity: 95, Likelihood: 900, Published: 5, Exploited: 8,
				Inside: []bool{true, false, false}}}},
		{Name: "worker", Shared: true, Releases: []Release{
			{Requires: []rules.Requirement{{Package: 1, From: 0, To: 1}}},
			{Requires: []rules.Requirement{{Package: 1, From: 1, To: 2}}}}}}}
	for d := 0; d < deployments; d++ {
		in.Deployments = append(in.Deployments, Deployment{ID: string(rune('a' + d)), Criticality: 3,
			Windows: [7]bool{true, true, true, true, true, true, true},
			Running: []Running{{Package: 0},
				{Package: 1, Open: []Open{{Advisory: 0, Opened: 5, FixBy: 12, AcceptedUntil: -1}}}, {Package: 2}}})
	}
	return in
}

func TestUpgradesThatNeedEachOtherGoTogether(t *testing.T) {
	var want []Upgrade
	for d := 0; d < 2; d++ {
		for p := 0; p < 3; p++ {
			want = append(want, Upgrade{Deployment: d, Package: p, Release: 1})
		}
	}
	if got := Plan(bundleInput(3, 2)); !reflect.DeepEqual(got, want) {
		t.Errorf("three slots: plan %v, want %v", got, want)
	}
	if got := Plan(bundleInput(2, 2)); len(got) != 0 {
		t.Errorf("two slots: plan %v, want none: no set fits", got)
	}
}

func TestBundleKeepsItsReleasesInOrder(t *testing.T) {
	var b bundle
	for _, release := range []int32{7, 2, 9, 2} {
		b = b.with(release)
	}
	if want := (bundle{2, 7, 9}); b != want || b.size() != 3 {
		t.Errorf("bundle %v of %d, want %v", b, b.size(), want)
	}
	if b, want := b.without(7), (bundle{2, 9}); b != want {
		t.Errorf("without 7: %v, want %v", b, want)
	}
}
