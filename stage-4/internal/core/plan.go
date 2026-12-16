package core

import (
	"fmt"
	"log"
	"runtime/debug"

	"exposure/internal/rules"
	"exposure/internal/version"
)

// upgrades asks the planner for the day's plan and holds its answer to the rules. The indexes
// are those of plannerInput.
func (s *state) upgrades(day int64, slots int, plan propose) []rules.Upgrade {
	in := s.plannerInput(day, slots)
	proposed, err := ask(plan, in)
	if err != nil {
		log.Printf("plan for day %d: %v", day, err)
	}
	lawful, faults := rules.Settle(in, proposed)
	if len(faults) > 0 {
		log.Printf("plan for day %d: the planner's answer was repaired: %d faults, first: %s",
			day, len(faults), faults[0])
	}
	return lawful
}

// ask turns a panic of the planner into an empty proposal, which rules.Settle then completes.
func ask(plan propose, in *rules.Input) (proposed []rules.Upgrade, err error) {
	defer func() {
		if p := recover(); p != nil {
			proposed, err = nil, fmt.Errorf("the planner failed: %v\n%s", p, debug.Stack())
		}
	}()
	return plan(in), nil
}

// plannerInput is the state as the planner sees it. Indexes of deployments, packages, releases
// and advisories are those of s.deployments, s.packages, pkg.releases and pkg.advisories. The
// planner must not change it, because the next plan uses most of it again.
func (s *state) plannerInput(day int64, slots int) *rules.Input {
	if s.planFleet == nil {
		s.planFleet = s.plannerFleet()
	}
	in := *s.planFleet
	in.Day, in.Slots, in.PastSlots, in.PastPlans = day, slots, s.pastSlots, s.pastPlans
	in.Memory, in.ScanLags = s.planMemory, s.scanLags
	in.Recent = s.recentPlans(day)
	for i, d := range s.deployments {
		in.Deployments[i].Frozen = d.freezesFrom(day)
	}
	return &in
}

// plannerFleet is the part of the planner's input that stays the same while nothing but plans is
// accepted: packages and deployments. Many plans may wait for their turn at once, and building
// it is most of what each of them costs besides the planning.
func (s *state) plannerFleet() *rules.Input {
	in := &rules.Input{
		Packages:    make([]rules.Package, len(s.packages)),
		Deployments: make([]rules.Deployment, len(s.deployments)),
	}
	for i := range s.recent { // releases and packages may have other indexes now
		s.recent[i].upgrades = nil
	}
	for i, p := range s.packages {
		if p.forPlanner == nil {
			p.forPlanner = p.plannerView()
			p.forPlanner.Revision = s.nextRevision()
		}
		in.Packages[i] = *p.forPlanner
	}

	runs, exposures := 0, 0
	for _, d := range s.deployments {
		runs += len(d.running())
		exposures += len(d.exposures)
	}
	// One array for each kind, and the same ones every time: at the largest size they take
	// megabytes, and clearing new ones would be most of the work. Only one plan is made at a
	// time, and the planner keeps nothing of its input.
	s.planRunning = resized(s.planRunning, runs)
	s.planOpen = resized(s.planOpen, exposures)
	allRunning, allOpen := s.planRunning, s.planOpen
	for i, d := range s.deployments {
		runs := len(d.running())
		in.Deployments[i] = d.plannerView(allRunning[:runs:runs], allOpen[:len(d.exposures)])
		in.Deployments[i].Team = s.teams[d.team]
		allRunning = allRunning[runs:]
		allOpen = allOpen[len(d.exposures):]
	}
	return in
}

// resized returns a slice of n elements, in the memory of old when that is large enough. The
// elements may hold old values. It is never nil, so that equal inputs of a planner are equal.
func resized[T any](old []T, n int) []T {
	if old == nil || cap(old) < n {
		return make([]T, n)
	}
	return old[:n]
}

// freezesFrom returns the freezes that are not over on the day.
func (d *deployment) freezesFrom(day int64) []rules.Span {
	var left []rules.Span
	for _, f := range d.freezes {
		if f.until >= day {
			left = append(left, rules.Span{From: f.from, Until: f.until})
		}
	}
	return left
}

// plannerView fills running and open, which have exactly the room the deployment needs.
func (d *deployment) plannerView(running []rules.Running, open []rules.Open) rules.Deployment {
	now := &d.settings[len(d.settings)-1]
	out := rules.Deployment{
		ID: d.id, Criticality: now.criticality, LastScan: -1, Running: running,
	}
	if n := len(d.scans); n > 0 {
		out.LastScan = d.scans[n-1].from.day
	}
	for _, w := range now.windows {
		out.Windows[w] = true
	}
	counts := make([]int, len(running))
	for i := range d.exposures {
		counts[d.exposures[i].slot]++
	}
	for i, r := range d.running() {
		running[i] = rules.Running{
			Package: r.release.pkg.index, Release: r.release.index, Open: open[:0:counts[i]],
		}
		open = open[counts[i]:]
	}
	for i := range d.exposures {
		e := &d.exposures[i]
		r := &running[e.slot]
		r.Open = append(r.Open, rules.Open{
			Advisory: e.advisory.index, Opened: e.opened.day,
			FixBy:         fixBy(e.opened.day, e.advisory.current().severity),
			AcceptedUntil: d.lastAccepted(e.advisory),
		})
	}
	return out
}

// plannerView returns the package as the planner sees it. plannerFleet keeps it until a release,
// a yank, an advisory or what revises one changes it, or a release of a package it requires,
// because it can hold 600 times 3,000 entries.
func (p *pkg) plannerView() *rules.Package {
	view := &rules.Package{
		Name:       p.name,
		Shared:     p.sharesSlots(),
		Releases:   make([]rules.Release, len(p.releases)),
		Advisories: make([]rules.Advisory, len(p.advisories)),
	}
	p.requireCells = p.requireCells[:0]
	for _, r := range p.releases {
		for _, q := range r.requires {
			p.requireCells = append(p.requireCells, rules.Requirement{
				Package: q.pkg.index, From: q.inside.from, To: q.inside.to,
				Capped: q.wants.Fixed != nil,
			})
		}
	}
	requires := p.requireCells
	for i, r := range p.releases {
		n := len(r.requires)
		view.Releases[i] = rules.Release{Day: r.day, Yanked: r.yanked, Requires: requires[:n:n]}
		requires = requires[n:]
	}
	inside := p.releasesInside()
	for i, a := range p.advisories {
		exploited := int64(-1)
		if a.exploited != nil {
			exploited = a.exploited.since
		}
		view.Advisories[i] = rules.Advisory{
			ID: a.id, Severity: a.current().severity, Likelihood: a.likelihood,
			Published: a.published, Exploited: exploited, Inside: inside[i],
			Withdrawn: a.current().withdrawn,
		}
	}
	return view
}

// sharesSlots tells whether the upgrades of the package to one version take one slot together
// rather than one each (stage 2, "Plans").
func (n pkgName) sharesSlots() bool { return n.ecosystem != version.Plain }

// releasesInside tells for every advisory and release whether the one covers the other now.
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
		for _, s := range a.current().stretches {
			copy(rows[i][s.from:s.to], yes)
		}
	}
	return rows
}
