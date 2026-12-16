package core

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"exposure/internal/version"
	"exposure/internal/wire"
)

// The limits of what stage 4 added. See TestLimits.

const (
	revisedDay   = 30                     // the highest day of lateAndRevised before it measures
	changeAtMost = 100 * time.Millisecond // of one late scan, amendment or withdrawal alone
)

// lateAndRevised measures the longest single changes of the past: a late scan that moves all 30
// packages with their 600 advisories, each amended on every one of the 14 days it tells about,
// and amendments and withdrawals that open or close an exposure on all 300 deployments.
func lateAndRevised(t *testing.T) {
	c := &clock{t: t}
	g := samePackagesRig(t, inGroups)
	defer func() { g.s.Close() }()
	e := func(p int) version.Ecosystem { return []version.Ecosystem{version.Wren, version.Crane}[p%2] }
	amend := func(i, day, fixed int) {
		p := i % fullRunning
		g.want(g.post(feedToken, "amendments", fmt.Sprintf("ADV-%04d", i), fmt.Sprintf(
			`{"day":%d,"ranges":[{"introduced":null,"fixed":%q}]}`, day, longVersion(e(p), fixed, false))), 200, "")
	}
	for day := revisedDay - lateDays; day <= revisedDay; day++ {
		for i := range fullAdvisories {
			amend(i, day, 10+80*((day+i)%2)) // covers nothing that runs on one day, and all on the next
		}
	}
	t.Logf("state: %s; memory: %s", g.s.Summary(opsToken, wire.Moment{}, "").Body, memory())

	late := func(d, day, shift int) {
		g.scanSamePackages(d, day, func(d, p int) int { return inGroups(d, p) + shift })
	}
	for d := range 20 {
		c.time("late scan, nothing after it", changeAtMost, func() { late(d, revisedDay-lateDays, 5) })
		late(d, revisedDay, 7)
		c.time("late scan before another", changeAtMost, func() { late(d, revisedDay-lateDays, 3) })
	}
	together(c, "50 late scans at once", func(i int) wire.Response {
		late(20+i, revisedDay-lateDays, 5)
		return wire.Response{Status: 200}
	})
	for i := range 40 {
		c.time("amendment that closes 300", changeAtMost, func() { amend(i, revisedDay, 10) })
		c.time("amendment that opens 300", changeAtMost, func() { amend(i, revisedDay, 90) })
		c.time("plan input after an amendment", time.Second, func() { g.s.state.plannerInput(revisedDay, 1000) })
		c.time("withdrawal that closes 300", changeAtMost, func() {
			g.want(g.post(feedToken, "withdrawal", fmt.Sprintf("ADV-%04d", i), fmt.Sprintf(`{"day":%d}`, revisedDay)), 200, "")
		})
	}
	together(c, "50 amendments at once", func(i int) wire.Response {
		amend(50+i, revisedDay, 10)
		return wire.Response{Status: 200}
	})
	c.readThePast(g, revisedDay)
	c.print()
}

// scansComeLate is the past that takes most memory and work: the scans of comeAndGo, but those
// of 15 days each come in a random order, when the last of the days has been reached already.
func scansComeLate(t *testing.T) {
	c := &clock{t: t}
	g := comeAndGoRig(t)
	defer func() { g.s.Close() }()
	order := rand.New(rand.NewSource(1))
	for first := 0; first < fullDays; first += lateDays + 1 {
		last := first + lateDays
		g.want(g.post(opsToken, "changes", "d000", fmt.Sprintf(`{"day":%d,"criticality":3}`, last)), 200, "")
		for _, i := range order.Perm((lateDays + 1) * fullDeployments) {
			c.time("POST scans", changeAtMost, func() { g.scanComeAndGo(i%fullDeployments, first+i/fullDeployments) })
		}
	}
	c.measureThePast(g, fullDays-1)
}
