package core

import (
	"fmt"
	"log"
	"runtime/debug"

	"exposure/internal/planner"
	"exposure/internal/version"
)

// upgrades asks the planner for the day's plan, checks it, and names what it chose.
func (s *state) upgrades(day int64, slots int, plan propose) []upgradeEntry {
	in := s.plannerInput(day, slots)
	proposed, err := ask(plan, in)
	if err != nil {
		log.Printf("plan for day %d: %v", day, err)
	}
	lawful, faults := settle(in, proposed)
	if len(faults) > 0 {
		log.Printf("plan for day %d: the planner's answer was repaired: %d faults, first: %s",
			day, len(faults), faults[0])
	}
	named := make([]upgradeEntry, len(lawful))
	for i, u := range lawful {
		p := s.packages[u.Package]
		named[i] = upgradeEntry{
			Deployment: s.deployments[u.Deployment].id, packageRef: refTo(p.pkgName),
			Version: p.releases[u.Release].version.String(),
		}
	}
	return named
}

// ask turns a panic of the planner into an empty proposal, which settle then completes.
func ask(plan propose, in *planner.Input) (proposed []planner.Upgrade, err error) {
	defer func() {
		if p := recover(); p != nil {
			proposed, err = nil, fmt.Errorf("the planner failed: %v\n%s", p, debug.Stack())
		}
	}()
	return plan(in), nil
}

// plannerInput is the state as the planner sees it. Indexes of deployments, packages, releases
// and advisories are those of s.deployments, s.packages, pkg.releases and pkg.advisories.
func (s *state) plannerInput(day int64, slots int) *planner.Input {
	in := &planner.Input{
		Day: day, Slots: slots, PastSlots: s.pastSlots, PastPlans: s.pastPlans,
		Packages:    make([]planner.Package, len(s.packages)),
		Deployments: make([]planner.Deployment, len(s.deployments)),
	}
	for i, p := range s.packages {
		in.Packages[i] = *p.plannerView()
	}

	runs, exposures := 0, 0
	for _, d := range s.deployments {
		runs += len(d.running)
		exposures += len(d.exposures)
	}
	// One array for each kind, and the same ones for every plan: at the largest size they take
	// megabytes, and clearing new ones would be most of the work. Only one plan is made at a
	// time, and the planner keeps nothing of its input.
	s.planRunning = resized(s.planRunning, runs)
	s.planOpen = resized(s.planOpen, exposures)
	allRunning, allOpen := s.planRunning, s.planOpen
	for i, d := range s.deployments {
		in.Deployments[i] = d.plannerView(allRunning[:len(d.running):len(d.running)],
			allOpen[:len(d.exposures)])
		in.Deployments[i].Frozen = d.freezesFrom(day)
		allRunning = allRunning[len(d.running):]
		allOpen = allOpen[len(d.exposures):]
	}
	return in
}

// resized returns a slice of n elements, in the memory of old when that is large enough. The
// elements may hold old values.
func resized[T any](old []T, n int) []T {
	if cap(old) < n {
		return make([]T, n)
	}
	return old[:n]
}

// freezesFrom returns the freezes that are not over on the day.
func (d *deployment) freezesFrom(day int64) []planner.Span {
	var left []planner.Span
	for _, f := range d.freezes {
		if f.until >= day {
			left = append(left, planner.Span{From: f.from, Until: f.until})
		}
	}
	return left
}

// plannerView fills running and open, which have exactly the room the deployment needs.
func (d *deployment) plannerView(running []planner.Running, open []planner.Open) planner.Deployment {
	out := planner.Deployment{
		ID: d.id, Criticality: d.criticality, LastScan: -1, Running: running,
	}
	if d.lastScan != nil {
		out.LastScan = *d.lastScan
	}
	for _, w := range d.windows {
		out.Windows[w] = true
	}
	counts := make([]int, len(d.running))
	for i := range d.exposures {
		counts[d.exposures[i].slot]++
	}
	for i, r := range d.running {
		running[i] = planner.Running{
			Package: r.release.pkg.index, Release: r.release.index, Open: open[:0:counts[i]],
		}
		open = open[counts[i]:]
	}
	for i := range d.exposures {
		e := &d.exposures[i]
		r := &running[e.slot]
		r.Open = append(r.Open, planner.Open{
			Advisory: e.advisory.index, Opened: e.opened, FixBy: e.fixBy,
		})
	}
	return out
}

// plannerView returns the package as the planner sees it. It is kept until a release, an
// advisory, a flag or a yank changes it, because it can hold 600 times 3,000 entries.
func (p *pkg) plannerView() *planner.Package {
	if p.forPlanner != nil {
		return p.forPlanner
	}
	view := &planner.Package{
		Name:       p.name,
		Shared:     p.sharesSlots(),
		Releases:   make([]planner.Release, len(p.releases)),
		Advisories: make([]planner.Advisory, len(p.advisories)),
	}
	for i, r := range p.releases {
		view.Releases[i] = planner.Release{Day: r.day, Yanked: r.yanked}
	}
	inside := p.releasesInside()
	for i, a := range p.advisories {
		exploited := int64(-1)
		if a.exploitedDay != nil {
			exploited = *a.exploitedDay
		}
		view.Advisories[i] = planner.Advisory{
			ID: a.id, Severity: a.severity, Likelihood: a.likelihood,
			Published: a.published, Exploited: exploited, Inside: inside[i],
		}
	}
	p.forPlanner = view
	return view
}

// sharesSlots tells whether the upgrades of the package to one version take one slot together
// rather than one each (stage 2, "Plans").
func (n pkgName) sharesSlots() bool { return n.ecosystem != version.Plain }

// releasesInside tells for every advisory and release whether the one covers the other.
func (p *pkg) releasesInside() [][]bool {
	width := len(p.releases)
	p.insideCells = resized(p.insideCells, width*(len(p.advisories)+1))
	cells := p.insideCells
	clear(cells)
	yes := cells[width*len(p.advisories):] // copying a stretch of these is faster than a loop
	for i := range yes {
		yes[i] = true
	}
	rows := make([][]bool, len(p.advisories))
	for i, a := range p.advisories {
		rows[i] = cells[i*width : (i+1)*width : (i+1)*width]
		for _, s := range a.stretches {
			copy(rows[i][s.from:s.to], yes)
		}
	}
	return rows
}
