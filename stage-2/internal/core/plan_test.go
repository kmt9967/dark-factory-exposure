package core

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"exposure/internal/planner"
	"exposure/internal/wire"
)

// planRig has d1 and d3 on libz 1.0.0 and d2 on 1.1.0, exposed to A1 (fixed in 1.2.0). On day 1
// only d3 has a window, on day 7 all have.
func planRig(t *testing.T, plan propose) *rig {
	g := newRig(t)
	g.release("libz", 0, "1.2.0", "1.0.0", "1.3.0", "1.1.0")
	g.advise("A1", 50, 0)
	g.scan("d1", "1.0.0", 0)
	g.scan("d2", "1.1.0", 0)
	g.scan("d3", "1.0.0", 0)
	if plan != nil {
		g.s.plan = plan
	}
	return g
}

func (g *rig) planned(body string) []wire.UpgradeView {
	g.t.Helper()
	return decode[wire.PlanBody](g, g.post(opsToken, "plans", "", body)).Plan.Upgrades
}

func TestPlanNamesWhatThePlannerChose(t *testing.T) {
	g := planRig(t, func(in *planner.Input) []planner.Upgrade {
		if in.Slots == 0 {
			return nil
		}
		return []planner.Upgrade{{Deployment: 2, Package: 0, Release: 2}} // d3, libz 1.2.0
	})
	want := []wire.UpgradeView{{DeploymentID: "d3", Ecosystem: "plain", Package: "libz", Version: "1.2.0"}}
	if got := g.planned(`{"day":1,"slots":5}`); !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if len(g.exposures()) != 3 {
		t.Error("a plan changed what is exposed")
	}
	if got := g.planned(`{"day":2,"slots":0}`); len(got) != 0 {
		t.Errorf("%v in no slots", got)
	}
}

// A plan that breaks rule 3 or 4 never leaves the service, whatever the planner does.
func TestUnlawfulPlansAreRepaired(t *testing.T) {
	const d1, d2, d3, libz = 0, 1, 2, 0
	u := func(d, p, r int) planner.Upgrade { return planner.Upgrade{Deployment: d, Package: p, Release: r} }
	full := []planner.Upgrade{u(d2, libz, 2), u(d1, libz, 2), u(d3, libz, 2)}
	for name, c := range map[string]struct {
		day, slots int64
		proposed   []planner.Upgrade
		want       []planner.Upgrade
	}{
		"lawful stays":       {7, 3, []planner.Upgrade{u(d1, libz, 3), u(d3, libz, 2), u(d2, libz, 2)}, []planner.Upgrade{u(d1, libz, 3), u(d3, libz, 2), u(d2, libz, 2)}},
		"nothing":            {7, 9, nil, full},
		"outside windows":    {1, 9, []planner.Upgrade{u(d1, libz, 2)}, full[2:]},
		"too many":           {7, 1, []planner.Upgrade{u(d3, libz, 2), u(d2, libz, 2)}, []planner.Upgrade{u(d3, libz, 2)}},
		"twice":              {7, 2, []planner.Upgrade{u(d3, libz, 2), u(d3, libz, 3)}, []planner.Upgrade{u(d3, libz, 2), u(d2, libz, 2)}},
		"not newer":          {7, 1, []planner.Upgrade{u(d2, libz, 1)}, full[:1]},
		"unknown indexes":    {7, 1, []planner.Upgrade{u(d2, libz, 4), u(3, 0, 2), u(-1, 0, 2), u(d2, 7, 1)}, full[:1]},
		"useless but lawful": {7, 1, []planner.Upgrade{u(d1, libz, 1)}, []planner.Upgrade{u(d1, libz, 1)}},
	} {
		t.Run(name, func(t *testing.T) {
			g := planRig(t, nil)
			in := g.s.state.plannerInput(c.day, int(c.slots))
			got, faults := settle(in, c.proposed)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
			if (len(faults) == 0) != (name == "lawful stays" || name == "useless but lawful") {
				t.Errorf("faults: %v", faults)
			}
		})
	}
	g := planRig(t, func(*planner.Input) []planner.Upgrade { panic("broken") })
	if got := g.planned(`{"day":7,"slots":9}`); len(got) != 3 || got[0].DeploymentID != "d2" {
		t.Errorf("after a panic: %v", got)
	}
}

// What no release closes does not count as a wasted slot.
func TestNothingToCloseLeavesSlotsFree(t *testing.T) {
	g := planRig(t, func(*planner.Input) []planner.Upgrade { return nil })
	g.adviseRange("A0", "libz", `{"introduced":null,"fixed":null}`, 100, 0)
	for _, d := range []string{"d1", "d2", "d3"} {
		g.scan(d, "1.2.0", 1)
	}
	if got := g.planned(`{"day":7,"slots":9}`); len(got) != 0 {
		t.Errorf("%v closes nothing", got)
	}
}

func TestPlannerSeesTheState(t *testing.T) {
	var in planner.Input
	g := planRig(t, func(given *planner.Input) []planner.Upgrade { in = *given; return nil })
	g.adviseRange("A0", "libz", `{"introduced":"1.1.0","fixed":"1.2.0"},{"introduced":"1.2.1","fixed":null}`, 90, 2)
	g.flag("A0", 3)
	g.want(g.post(opsToken, "changes", "d2", `{"day":4,"criticality":2,"windows":[4]}`), 200, "")
	g.release("libz", 5, "1.2.1")
	g.planned(`{"day":5,"slots":4}`)
	libz := in.Packages[0]
	if len(libz.Releases) != 5 || libz.Releases[3].Day != 5 || in.Day != 5 || in.Slots != 4 {
		t.Errorf("input %+v", in)
	}
	wantA0 := planner.Advisory{ID: "A0", Severity: 90, Likelihood: 7, Published: 2, Exploited: 3,
		Inside: []bool{false, true, false, true, true}}
	if !reflect.DeepEqual(libz.Advisories[0], wantA0) || libz.Advisories[1].Exploited != -1 {
		t.Errorf("advisories %+v", libz.Advisories)
	}
	want := planner.Deployment{ID: "d2", Criticality: 2, Windows: [7]bool{4: true}, LastScan: 0,
		Running: []planner.Running{{Package: 0, Release: 1, Open: []planner.Open{
			{Advisory: 0, Opened: 2, FixBy: 9}, {Advisory: 1, Opened: 0, FixBy: 90}}}}}
	if !reflect.DeepEqual(in.Deployments[1], want) {
		t.Errorf("deployment %+v\nwant %+v", in.Deployments[1], want)
	}
}

// A repeated plan is the stored one: after a restart the planner is not asked again.
func TestPlansAreReplayedNotPlannedAgain(t *testing.T) {
	g := planRig(t, nil)
	first := g.postKey(opsToken, "plans", "", "p", `{"day":7,"slots":2}`)
	check := func() {
		t.Helper()
		g.s.plan = func(*planner.Input) []planner.Upgrade { t.Error("planned again"); return nil }
		g.body(g.postKey(opsToken, "plans", "", "p", `{"day":7,"slots":2}`), 201, string(first.Body))
		g.want(g.post(opsToken, "plans", "", `{"day":7,"slots":2}`), 409, "already_planned")
	}
	g.release("libz", 7, "1.2.1")
	g.restart()
	check()
	g.reimport()
	check()
}

// The planner is told to be quick exactly when other plans wait, and reads go on meanwhile.
func TestPlannerIsHurriedWhenPlansWait(t *testing.T) {
	entered, leave := make(chan bool), make(chan bool)
	g := planRig(t, func(in *planner.Input) []planner.Upgrade {
		entered <- in.Quick
		<-leave
		return nil
	})
	var done sync.WaitGroup
	ask := func(day int) {
		done.Add(1)
		go func() {
			defer done.Done()
			g.postKey(opsToken, "plans", "", fmt.Sprint(day), fmt.Sprintf(`{"day":%d,"slots":1}`, day))
		}()
	}
	ask(10)
	if <-entered {
		t.Error("hurried although nobody waits")
	}
	g.want(g.s.Summary(opsToken), 200, "") // would hang if a plan held up the reads
	ask(11)
	ask(11) // the same request again: only one of the two is planned
	ask(11)
	for g.s.plansWaiting.Load() < 3 {
		time.Sleep(time.Millisecond)
	}
	leave <- true
	if !<-entered {
		t.Error("not hurried although others wait")
	}
	leave <- true
	done.Wait()
}

// The planner learns how many slots earlier plans had on each day of the week, also after a
// restart and an import. Refused and repeated plans do not count.
func TestPlannerKnowsThePastSlots(t *testing.T) {
	g := newRig(t)
	plan := func(day, slots int, wantSlots [7]int64, wantPlans [7]int) {
		t.Helper()
		asked := false
		g.s.plan = func(in *planner.Input) []planner.Upgrade {
			asked = true
			if in.PastSlots != wantSlots || in.PastPlans != wantPlans {
				t.Errorf("day %d: %v slots in %v plans, want %v in %v", day, in.PastSlots, in.PastPlans, wantSlots, wantPlans)
			}
			return nil
		}
		body := fmt.Sprintf(`{"day":%d,"slots":%d}`, day, slots)
		g.want(g.postKey(opsToken, "plans", "", fmt.Sprint(day), body), 201, "")
		if !asked {
			t.Errorf("day %d: the planner was not asked", day)
		}
		g.want(g.postKey(opsToken, "plans", "", fmt.Sprint(day), body), 201, "")
		g.want(g.post(opsToken, "plans", "", body), 409, "already_planned")
	}
	plan(1, 36, [7]int64{}, [7]int{})
	plan(6, 12, [7]int64{1: 36}, [7]int{1: 1})
	g.restart()
	plan(8, 30, [7]int64{1: 36, 6: 12}, [7]int{1: 1, 6: 1})
	g.reimport()
	plan(13, 0, [7]int64{1: 66, 6: 12}, [7]int{1: 2, 6: 1})
	plan(14, 1000, [7]int64{1: 66, 6: 12}, [7]int{1: 2, 6: 2})
	plan(15, 5, [7]int64{0: 1000, 1: 66, 6: 12}, [7]int{0: 1, 1: 2, 6: 2})
	g.reset(smallFleet)
	plan(0, 5, [7]int64{}, [7]int{})
}
