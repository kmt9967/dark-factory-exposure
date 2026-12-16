package core

import (
	"cmp"
	"fmt"
	"slices"

	"exposure/internal/planner"
)

// settle holds a proposed plan to rules 3 and 4 of §1. It drops every upgrade that rule 3 does
// not allow, and fills slots that rule 4 does not let stay free. It returns what it had to
// correct; a lawful proposal comes back as it is.
func settle(in *planner.Input, proposed []planner.Upgrade) (plan []planner.Upgrade, faults []string) {
	taken := make(map[[2]int]bool, len(proposed)) // deployment and package
	plan = make([]planner.Upgrade, 0, len(proposed))
	for _, u := range proposed {
		pair := [2]int{u.Deployment, u.Package}
		problem := ""
		switch {
		case len(plan) == in.Slots:
			problem = "more upgrades than slots"
		case taken[pair]:
			problem = "a second upgrade of the same package on the same deployment"
		default:
			problem = unlawful(in, u)
		}
		if problem != "" {
			faults = append(faults, fmt.Sprintf("%+v: %s", u, problem))
			continue
		}
		taken[pair] = true
		plan = append(plan, u)
	}
	if len(plan) < in.Slots {
		missing := closing(in, taken)
		missing = missing[:min(len(missing), in.Slots-len(plan))]
		for _, u := range missing {
			faults = append(faults, fmt.Sprintf("%+v would close an exposure in a free slot", u))
		}
		plan = append(plan, missing...)
	}
	return plan, faults
}

// unlawful says why rule 3 does not allow an upgrade, or "".
func unlawful(in *planner.Input, u planner.Upgrade) string {
	if u.Deployment < 0 || u.Deployment >= len(in.Deployments) {
		return "no such deployment"
	}
	d := &in.Deployments[u.Deployment]
	if !d.Windows[weekday(in.Day)] {
		return "the day is not in the deployment's windows"
	}
	i := slices.IndexFunc(d.Running, func(r planner.Running) bool { return r.Package == u.Package })
	switch {
	case i < 0:
		return "the deployment does not run the package"
	case u.Release <= d.Running[i].Release:
		return "not newer than what runs"
	case u.Release >= len(in.Packages[u.Package].Releases):
		return "not a released version"
	}
	return ""
}

// closing lists, for every deployment and package that is not taken, the upgrade that the
// starting policy (§14) would make, in its order: an empty list means rule 4 is satisfied.
func closing(in *planner.Input, taken map[[2]int]bool) []planner.Upgrade {
	type candidate struct {
		upgrade  planner.Upgrade
		weight   int64
		advisory string
	}
	var found []candidate
	newest := newestOutside(in.Packages)
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		if !deployment.Windows[weekday(in.Day)] {
			continue
		}
		for _, r := range deployment.Running {
			if taken[[2]int{d, r.Package}] {
				continue
			}
			advisories := in.Packages[r.Package].Advisories
			heaviest, most := -1, int64(-1)
			for _, o := range r.Open { // in advisory id order, so the first of equals stays
				if newest[r.Package][o.Advisory] <= r.Release {
					continue
				}
				a := &advisories[o.Advisory]
				w := weight(deployment.Criticality, a.Severity, a.Exploited >= 0,
					isOverdue(o.FixBy, in.Day))
				if w > most {
					heaviest, most = o.Advisory, w
				}
			}
			if heaviest < 0 {
				continue
			}
			release := r.Release + 1
			for advisories[heaviest].Inside[release] {
				release++
			}
			found = append(found, candidate{
				planner.Upgrade{Deployment: d, Package: r.Package, Release: release},
				most, advisories[heaviest].ID,
			})
		}
	}
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight),
			cmp.Compare(a.upgrade.Deployment, b.upgrade.Deployment),
			cmp.Compare(a.advisory, b.advisory))
	})
	upgrades := make([]planner.Upgrade, len(found))
	for i, c := range found {
		upgrades[i] = c.upgrade
	}
	return upgrades
}

// newestOutside returns for every package and advisory the newest release that the advisory
// does not cover, or -1. Some upgrade closes an exposure exactly when it is newer than what
// runs.
func newestOutside(packages []planner.Package) [][]int {
	newest := make([][]int, len(packages))
	for p := range packages {
		newest[p] = make([]int, len(packages[p].Advisories))
		for a := range newest[p] {
			inside := packages[p].Advisories[a].Inside
			at := len(inside) - 1
			for at >= 0 && inside[at] {
				at--
			}
			newest[p][a] = at
		}
	}
	return newest
}
