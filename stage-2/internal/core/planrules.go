package core

import (
	"cmp"
	"fmt"
	"slices"

	"exposure/internal/planner"
)

// settle holds a proposed plan to rules 3 and 4 of §1. It drops every upgrade that rule 3 does
// not allow, and goes on with the starting policy (§14) where rule 4 does not let a slot stay
// free. It returns what it had to correct; a lawful proposal comes back as it is.
func settle(in *planner.Input, proposed []planner.Upgrade) (plan []planner.Upgrade, faults []string) {
	d := newDraft(in, len(proposed))
	for _, u := range proposed {
		if problem := d.unlawful(u); problem != "" {
			faults = append(faults, fmt.Sprintf("%+v: %s", u, problem))
			continue
		}
		d.add(u)
	}
	if d.wastesSlots() {
		lawful := len(d.upgrades)
		d.fill()
		for _, u := range d.upgrades[lawful:] {
			faults = append(faults, fmt.Sprintf("%+v would close an exposure in a free slot", u))
		}
	}
	return d.upgrades, faults
}

// draft is a plan in the making. All its upgrades are allowed by rule 3.
type draft struct {
	in       *planner.Input
	upgrades []planner.Upgrade
	slots    int // that the upgrades take

	// A plan can hold thousands of upgrades and waiting requests pay for each, so these are
	// slices and not maps.
	planned []bool   // by deployment and package, see pair
	targets [][]bool // by package and release: the ones that other upgrades may join; nil for none
}

func newDraft(in *planner.Input, size int) *draft {
	return &draft{
		in: in, upgrades: make([]planner.Upgrade, 0, size),
		planned: make([]bool, len(in.Deployments)*len(in.Packages)),
		targets: make([][]bool, len(in.Packages)),
	}
}

// pair is the place in planned of a package on a deployment.
func (d *draft) pair(deployment, pkg int) int { return deployment*len(d.in.Packages) + pkg }

func (d *draft) add(u planner.Upgrade) {
	d.slots += d.cost(u)
	d.planned[d.pair(u.Deployment, u.Package)] = true
	if p := &d.in.Packages[u.Package]; p.Shared {
		if d.targets[u.Package] == nil {
			d.targets[u.Package] = make([]bool, len(p.Releases))
		}
		d.targets[u.Package][u.Release] = true
	}
	d.upgrades = append(d.upgrades, u)
}

// cost is how many more slots the plan takes with the upgrade.
func (d *draft) cost(u planner.Upgrade) int {
	if t := d.targets[u.Package]; t != nil && t[u.Release] {
		return 0
	}
	return 1
}

// unlawful says why rule 3 does not allow to add the upgrade, or "".
func (d *draft) unlawful(u planner.Upgrade) string {
	if u.Deployment < 0 || u.Deployment >= len(d.in.Deployments) {
		return "no such deployment"
	}
	if !mayUpgrade(&d.in.Deployments[u.Deployment], d.in.Day) {
		return "the deployment is frozen or the day is not in its windows"
	}
	runs := d.in.Deployments[u.Deployment].Running
	i := slices.IndexFunc(runs, func(r planner.Running) bool { return r.Package == u.Package })
	switch {
	case i < 0:
		return "the deployment does not run the package"
	case u.Release <= runs[i].Release:
		return "not newer than what runs"
	case u.Release >= len(d.in.Packages[u.Package].Releases):
		return "not a released version"
	case d.in.Packages[u.Package].Releases[u.Release].Yanked:
		return "the release is yanked"
	case d.planned[d.pair(u.Deployment, u.Package)]:
		return "a second upgrade of the same package on the same deployment"
	case d.slots+d.cost(u) > d.in.Slots:
		return "more than the plan's slots"
	}
	return ""
}

// mayUpgrade tells whether a plan for the day may upgrade the deployment at all.
func mayUpgrade(d *planner.Deployment, day int64) bool {
	return d.Windows[weekday(day)] && !slices.ContainsFunc(d.Frozen, func(s planner.Span) bool {
		return span{s.From, s.Until}.includes(day)
	})
}

// wastesSlots tells whether the plan breaks rule 4: a slot is free, and some further upgrade
// would close an open exposure.
func (d *draft) wastesSlots() bool {
	if d.slots >= d.in.Slots {
		return false
	}
	wasted := false
	d.eachClosable(func(int, *planner.Running, *planner.Open) bool {
		wasted = true
		return false
	})
	return wasted
}

// eachClosable calls visit with every open exposure that an upgrade could still close, until
// visit returns false. Whether a slot is left for it is not considered.
func (d *draft) eachClosable(visit func(deployment int, r *planner.Running, o *planner.Open) bool) {
	newest := newestClosing(d.in.Packages)
	for i := range d.in.Deployments {
		deployment := &d.in.Deployments[i]
		if !mayUpgrade(deployment, d.in.Day) {
			continue
		}
		for j := range deployment.Running {
			r := &deployment.Running[j]
			if d.planned[d.pair(i, r.Package)] {
				continue
			}
			for k := range r.Open {
				o := &r.Open[k]
				if newest[r.Package][o.Advisory] > r.Release && !visit(i, r, o) {
					return
				}
			}
		}
	}
}

// fill goes on with the plan as the starting policy does, until no slot is free: exposures by
// weight, each closed by the oldest release that does it. Afterwards rule 4 holds.
func (d *draft) fill() {
	type candidate struct {
		deployment int
		running    *planner.Running
		advisory   *planner.Advisory
		weight     int64
	}
	var found []candidate
	d.eachClosable(func(i int, r *planner.Running, o *planner.Open) bool {
		a := &d.in.Packages[r.Package].Advisories[o.Advisory]
		found = append(found, candidate{i, r, a, weight(d.in.Deployments[i].Criticality,
			a.Severity, a.Exploited >= 0, isOverdue(o.FixBy, d.in.Day))})
		return true
	})
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(a.deployment, b.deployment),
			cmp.Compare(a.advisory.ID, b.advisory.ID))
	})
	for _, c := range found {
		if d.slots == d.in.Slots {
			break
		}
		pkg := c.running.Package
		if d.planned[d.pair(c.deployment, pkg)] {
			continue
		}
		release := c.running.Release + 1
		for !closes(&d.in.Packages[pkg], c.advisory, release) {
			release++
		}
		d.add(planner.Upgrade{Deployment: c.deployment, Package: pkg, Release: release})
	}
}

// closes tells whether a plan may move to the release to close an exposure to the advisory.
func closes(p *planner.Package, a *planner.Advisory, release int) bool {
	return !a.Inside[release] && !p.Releases[release].Yanked
}

// newestClosing returns for every package and advisory the newest release that closes an
// exposure to the advisory, or -1. Some upgrade closes an exposure exactly when this release is
// newer than what runs.
func newestClosing(packages []planner.Package) [][]int {
	newest := make([][]int, len(packages))
	for p := range packages {
		newest[p] = make([]int, len(packages[p].Advisories))
		for i := range newest[p] {
			a := &packages[p].Advisories[i]
			at := len(a.Inside) - 1
			for at >= 0 && !closes(&packages[p], a, at) {
				at--
			}
			newest[p][i] = at
		}
	}
	return newest
}
