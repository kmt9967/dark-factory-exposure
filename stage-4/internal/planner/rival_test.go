package planner

import (
	"fmt"
	"testing"

	"exposure/internal/rules"
)

// family is a fleet whose packages work together only in one generation: releases 0 to 4 with
// each other, and releases 5 and 6. All run release 3. Moving to release 4 is always possible
// and closes nothing; only releases 5 and 6 close the exposures.
func family(size, hosts, slots int) *Input {
	in := &Input{Day: 10, Slots: slots}
	for p := range size {
		pkg := Package{Name: fmt.Sprint("p", p), Shared: true}
		for r := range 7 {
			release := Release{Day: int64(r)}
			need := rules.Requirement{From: 0, To: 5, Capped: true}
			if r >= 5 {
				need = rules.Requirement{From: 5, To: 7, Capped: true}
			}
			for q := range size {
				if q != p {
					need.Package = q
					release.Requires = append(release.Requires, need)
				}
			}
			pkg.Releases = append(pkg.Releases, release)
		}
		pkg.Advisories = []Advisory{{ID: fmt.Sprint("A", p), Severity: 80, Likelihood: 300, Published: 5,
			Exploited: -1, Inside: []bool{true, true, true, true, true, false, false}}}
		in.Packages = append(in.Packages, pkg)
	}
	for d := range hosts {
		dep := Deployment{ID: fmt.Sprint("d", d), Criticality: 3,
			Windows: [7]bool{true, true, true, true, true, true, true}}
		for p := range size {
			dep.Running = append(dep.Running, Running{Package: p, Release: 3,
				Open: []Open{{Advisory: 0, Opened: 5, FixBy: 35, AcceptedUntil: -1}}})
		}
		in.Deployments = append(in.Deployments, dep)
	}
	return in
}

// A fix that moves more packages together than a set of the market holds is made all the same.
func TestPlanMakesFixesLargerThanTheMarketsSets(t *testing.T) {
	const hosts = 20
	for size := 2; size <= 12; size++ {
		in := family(size, hosts, size)
		settled, _ := rules.Settle(in, Plan(in))
		fixed := 0
		for _, u := range settled {
			if u.Release >= 5 {
				fixed++
			}
		}
		if fixed != size*hosts {
			t.Errorf("%d packages together: %d of %d upgrades reach a fixed release", size, fixed, size*hosts)
		}
	}
}
