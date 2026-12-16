package planner

import (
	"fmt"
	"testing"

	"exposure/internal/rules"
)

// asked is a fleet of the given teams with ten deployments each, all running release 0 of one
// package and asked yesterday to move to release 1. reported says which teams' scans came since.
func asked(reported ...bool) *Input {
	in := &Input{Day: 40, Slots: 5, ScanLags: [15]int{400, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1},
		Packages: []Package{{Name: "lib", Releases: []Release{{}, {Day: 30}},
			Advisories: []Advisory{{ID: "A", Severity: 80, Likelihood: 300, Published: 25,
				Exploited: -1, Inside: []bool{true, false}}}}},
		Recent: []rules.DayPlan{{Day: 39}}}
	for team, came := range reported {
		for range 10 {
			d := len(in.Deployments)
			run := Running{Open: []Open{{Opened: 25, FixBy: 55, AcceptedUntil: -1}}}
			last := int64(30)
			if came {
				run, last = Running{Release: 1}, 40
			}
			in.Deployments = append(in.Deployments, Deployment{ID: fmt.Sprintf("d%02d", d), Team: team,
				Criticality: 3, Windows: [7]bool{true, true, true, true, true, true, true},
				LastScan: last, Running: []Running{run}})
			in.Recent[0].Upgrades = append(in.Recent[0].Upgrades, Upgrade{Deployment: d, Release: 1})
		}
	}
	return in
}

func TestAnUpgradeWithoutAReportMayBeDone(t *testing.T) {
	in := asked(true)
	silent, shown := &in.Deployments[0], &in.Deployments[1]
	silent.LastScan, silent.Running[0].Release = 30, 0
	shown.LastScan, shown.Running[0].Release = 40, 0 // scanned since, and it still runs release 0
	c := learnChances(in)
	if got := c.of(in, 0, 0); got > 0.9 || got < 0.2 {
		t.Errorf("a silent upgrade counts with chance %.2f, want it in doubt", got)
	}
	if got := c.of(in, 1, 0); got < 0.95 {
		t.Errorf("an upgrade that a scan shows to have failed counts with chance %.2f, want about 1", got)
	}
}

func TestDoubtAboutASilentUpgradeFades(t *testing.T) {
	last := 0.0
	for ago := int64(1); ago <= recentDays; ago++ {
		in := asked(true)
		in.Deployments[0].LastScan, in.Deployments[0].Running[0].Release = 10, 0
		in.Recent[0].Day = in.Day - ago
		for d := 1; d < 10; d++ {
			in.Deployments[d].LastScan = in.Recent[0].Day + 1
		}
		got := learnChances(in).of(in, 0, 0)
		if got < last {
			t.Errorf("after %d days without a report the chance is %.2f, the day before %.2f", ago, got, last)
		}
		last = got
	}
	if last < 0.9 {
		t.Errorf("after %d days without a report the chance is only %.2f", recentDays, last)
	}
}

func TestASilentTeamIsAway(t *testing.T) {
	in := asked(false, true)
	c := learnChances(in)
	if c.here[0] > 0.3 || c.here[1] < 0.9 {
		t.Errorf("chances of being there %.2f, want the first team away and the second there", c.here)
	}
	// Once its upgrades show again, the team is back.
	in.Recent = append([]rules.DayPlan{{Day: 35, Upgrades: in.Recent[0].Upgrades}}, in.Recent...)
	for d := range 10 {
		in.Deployments[d].LastScan, in.Deployments[d].Running[0].Release = 40, 1
	}
	if c := learnChances(in); c.here[0] < 0.9 {
		t.Errorf("a team whose upgrades show is there with chance %.2f", c.here[0])
	}
}

func TestSlotsGoToTheTeamThatIsThere(t *testing.T) {
	in := asked(false, true)
	for d := 10; d < 20; d++ { // the second team has the same exposure in another package
		in.Deployments[d].Running = append(in.Deployments[d].Running, Running{Package: 1,
			Open: []Open{{Opened: 25, FixBy: 55, AcceptedUntil: -1}}})
	}
	in.Packages = append(in.Packages, in.Packages[0])
	in.Packages[1].Name = "other"
	for _, u := range Plan(in) {
		if in.Deployments[u.Deployment].Team == 0 {
			t.Errorf("%v goes to the team that is away", u)
		}
	}
}

func TestAcceptedRiskCostsNothingUntilItsDay(t *testing.T) {
	in := asked(true)
	o := learn(in)
	f := o.newFuture(in, 0, 1)
	running := &Running{Open: []Open{{Opened: 25, FixBy: 41, AcceptedUntil: 45}}}
	own := ownCost(in.Day, o, f, running)
	if own[5] != 0 || own[6] == 0 {
		t.Errorf("costs %v on the last accepted day and %v after it, want nothing and then some", own[5], own[6])
	}
	running.Open[0].AcceptedUntil = -1
	if late := ownCost(in.Day, o, f, running); late[6] != own[6] {
		t.Errorf("after the accepted days it costs %v, want %v as if never accepted", own[6], late[6])
	}
}
