package core

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"exposure/internal/rules"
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
	g := planRig(t, func(in *rules.Input) []rules.Upgrade {
		if in.Slots == 0 {
			return nil
		}
		return []rules.Upgrade{{Deployment: 2, Package: 0, Release: 2}} // d3, libz 1.2.0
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
	u := func(d, p, r int) rules.Upgrade { return rules.Upgrade{Deployment: d, Package: p, Release: r} }
	full := []rules.Upgrade{u(d2, libz, 2), u(d1, libz, 2), u(d3, libz, 2)}
	for name, c := range map[string]struct {
		day, slots int64
		proposed   []rules.Upgrade
		want       []rules.Upgrade
	}{
		"lawful stays":       {7, 3, []rules.Upgrade{u(d1, libz, 3), u(d3, libz, 2), u(d2, libz, 2)}, []rules.Upgrade{u(d1, libz, 3), u(d3, libz, 2), u(d2, libz, 2)}},
		"nothing":            {7, 9, nil, full},
		"outside windows":    {1, 9, []rules.Upgrade{u(d1, libz, 2)}, full[2:]},
		"too many":           {7, 1, []rules.Upgrade{u(d3, libz, 2), u(d2, libz, 2)}, []rules.Upgrade{u(d3, libz, 2)}},
		"twice":              {7, 2, []rules.Upgrade{u(d3, libz, 2), u(d3, libz, 3)}, []rules.Upgrade{u(d3, libz, 2), u(d2, libz, 2)}},
		"not newer":          {7, 1, []rules.Upgrade{u(d2, libz, 1)}, full[:1]},
		"unknown indexes":    {7, 1, []rules.Upgrade{u(d2, libz, 4), u(3, 0, 2), u(-1, 0, 2), u(d2, 7, 1)}, full[:1]},
		"useless but lawful": {7, 1, []rules.Upgrade{u(d1, libz, 1)}, []rules.Upgrade{u(d1, libz, 1)}},
	} {
		t.Run(name, func(t *testing.T) {
			g := planRig(t, nil)
			in := g.s.state.plannerInput(c.day, int(c.slots))
			got, faults := rules.Settle(in, c.proposed)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
			if (len(faults) == 0) != (name == "lawful stays" || name == "useless but lawful") {
				t.Errorf("faults: %v", faults)
			}
		})
	}
	g := planRig(t, func(*rules.Input) []rules.Upgrade { panic("broken") })
	if got := g.planned(`{"day":7,"slots":9}`); len(got) != 3 || got[0].DeploymentID != "d2" {
		t.Errorf("after a panic: %v", got)
	}
}

// What no release closes does not count as a wasted slot.
func TestNothingToCloseLeavesSlotsFree(t *testing.T) {
	g := planRig(t, func(*rules.Input) []rules.Upgrade { return nil })
	g.adviseRange("A0", "libz", `{"introduced":null,"fixed":null}`, 100, 0)
	for _, d := range []string{"d1", "d2", "d3"} {
		g.scan(d, "1.2.0", 1)
	}
	if got := g.planned(`{"day":7,"slots":9}`); len(got) != 0 {
		t.Errorf("%v closes nothing", got)
	}
}

func TestPlannerSeesTheState(t *testing.T) {
	var in rules.Input
	g := planRig(t, func(given *rules.Input) []rules.Upgrade { in = *given; return nil })
	g.adviseRange("A0", "libz", `{"introduced":"1.1.0","fixed":"1.2.0"},{"introduced":"1.2.1","fixed":null}`, 90, 2)
	g.flag("A0", 3)
	g.want(g.post(opsToken, "changes", "d2", `{"day":4,"criticality":2,"windows":[4]}`), 200, "")
	g.release("libz", 5, "1.2.1")
	g.planned(`{"day":5,"slots":4}`)
	libz := in.Packages[0]
	if len(libz.Releases) != 5 || libz.Releases[3].Day != 5 || in.Day != 5 || in.Slots != 4 {
		t.Errorf("input %+v", in)
	}
	wantA0 := rules.Advisory{ID: "A0", Severity: 90, Likelihood: 7, Published: 2, Exploited: 3,
		Inside: []bool{false, true, false, true, true}}
	if !reflect.DeepEqual(libz.Advisories[0], wantA0) || libz.Advisories[1].Exploited != -1 {
		t.Errorf("advisories %+v", libz.Advisories)
	}
	want := rules.Deployment{ID: "d2", Team: 1, Criticality: 2, Windows: [7]bool{4: true}, LastScan: 0,
		Running: []rules.Running{{Package: 0, Release: 1, Open: []rules.Open{
			{Advisory: 0, Opened: 2, FixBy: 9, AcceptedUntil: -1}, {Advisory: 1, Opened: 0, FixBy: 90, AcceptedUntil: -1}}}}}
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
		g.s.plan = func(*rules.Input) []rules.Upgrade { t.Error("planned again"); return nil }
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
	g := planRig(t, func(in *rules.Input) []rules.Upgrade {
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
	g.want(g.s.Summary(opsToken, wire.Moment{}, ""), 200, "") // would hang if a plan held up the reads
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
		g.s.plan = func(in *rules.Input) []rules.Upgrade {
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

// Stage 2, "Plans": upgrades of one package to one version share a slot, except in plain.
func TestSlotsAreSharedByPackageAndVersion(t *testing.T) {
	g := newRig(t)
	// Indexes are in order: crane libz 0, heron libz 1, plain libz 2; d1, d2, d3.
	for _, ecosystem := range []string{"plain", "heron", "crane"} {
		g.releaseIn(ecosystem, "libz", 0, "1.0.0", "2.0.0", "2.1.0")
		g.adviseIn(ecosystem, "A-"+ecosystem, "libz", `{"introduced":null,"fixed":"2.0.0"}`, 50, 0)
	}
	for _, d := range []string{"d1", "d2", "d3"} {
		g.scanAll(d, 0, "crane libz 1.0.0", "heron libz 1.0.0", "plain libz 1.0.0")
	}
	const crane, heron, plain = 0, 1, 2
	u := func(d, p, r int) rules.Upgrade { return rules.Upgrade{Deployment: d, Package: p, Release: r} }
	everyHeron := []rules.Upgrade{u(0, heron, 1), u(1, heron, 1), u(2, heron, 1)}
	for name, c := range map[string]struct {
		slots    int
		proposed []rules.Upgrade
		want     int // how many of the proposed stay
		added    int // how many follow, so that rule 4 holds
	}{
		"one version takes one slot":       {1, everyHeron, 3, 0},
		"a second version takes another":   {1, []rules.Upgrade{u(0, heron, 1), u(1, heron, 2), u(2, heron, 1)}, 2, 0},
		"another ecosystem takes another":  {1, []rules.Upgrade{u(0, heron, 1), u(0, crane, 1)}, 1, 0},
		"plain takes one each":             {2, []rules.Upgrade{u(0, plain, 1), u(1, plain, 1), u(2, plain, 1)}, 2, 0},
		"joining when full is allowed":     {2, append([]rules.Upgrade{u(0, plain, 1)}, everyHeron...), 4, 0},
		"no slots allow nothing":           {0, everyHeron, 0, 0},
		"a free slot must be used":         {2, everyHeron, 3, 1},
		"all that can be closed is closed": {9, everyHeron, 3, 6},
	} {
		t.Run(name, func(t *testing.T) {
			got, faults := rules.Settle(g.s.state.plannerInput(0, c.slots), c.proposed)
			if len(got) != c.want+c.added || len(faults) != len(c.proposed)-c.want+c.added {
				t.Errorf("%v with %d faults", got, len(faults))
			}
		})
	}
}

// Nothing is repaired into a frozen deployment or a yanked release, nor left there.
func TestRepairsKnowFreezesAndYanks(t *testing.T) {
	g := newRig(t)
	g.releaseIn("heron", "libz", 0, "1", "2", "3")
	g.adviseIn("heron", "A1", "libz", `{"introduced":null,"fixed":"2"}`, 50, 0)
	for _, d := range []string{"d1", "d2", "d3"} {
		g.scanAll(d, 0, "heron libz 1")
	}
	g.yank("heron", "libz", "2", 0)
	g.want(g.post(opsToken, "freezes", "", `{"deployment_id":"d2","from":7,"until":7,"day":0}`), 201, "")
	u := func(d, r int) rules.Upgrade { return rules.Upgrade{Deployment: d, Release: r} }
	got, faults := rules.Settle(g.s.state.plannerInput(7, 5), []rules.Upgrade{u(0, 1), u(1, 2)})
	if want := []rules.Upgrade{u(0, 2), u(2, 2)}; !reflect.DeepEqual(got, want) || len(faults) != 4 {
		t.Errorf("%v, faults %v", got, faults)
	}
}

func TestPlannerSeesSharingYanksAndFreezes(t *testing.T) {
	g := newRig(t)
	g.releaseIn("wren", "a", 0, "2.0.0", "1.0.0")
	g.releaseIn("plain", "z", 0, "1.0.0")
	g.releaseIn("crane", "z", 0, "1.0.0")
	g.yank("wren", "a", "1.0.0+x", 1)
	for _, span := range []string{`"from":1,"until":3`, `"from":2,"until":4`, `"from":9,"until":9`} {
		g.want(g.post(opsToken, "freezes", "", `{"deployment_id":"d1",`+span+`,"day":1}`), 201, "")
	}
	in := g.s.state.plannerInput(4, 1)
	var got []string
	for _, p := range in.Packages {
		got = append(got, fmt.Sprintf("%s %v", p.Name, p.Shared))
		for _, r := range p.Releases {
			got = append(got, fmt.Sprintf("released on %d, yanked %v", r.Day, r.Yanked))
		}
	}
	if want := []string{"z true", "released on 0, yanked false", "z false", "released on 0, yanked false",
		"a true", "released on 0, yanked true", "released on 0, yanked false"}; !reflect.DeepEqual(got, want) {
		t.Errorf("packages %v, want %v", got, want)
	}
	if want := []rules.Span{{From: 2, Until: 4}, {From: 9, Until: 9}}; !reflect.DeepEqual(in.Deployments[0].Frozen, want) {
		t.Errorf("frozen %v, want %v", in.Deployments[0].Frozen, want)
	}
}

// comparePlansWithoutMemory checks that what earlier plans found out never changes a plan, since
// a restart or an import forgets it, and that the quick plans keep the rules as the model reads
// them. Nothing is carried out, so it can ask for days still to come: other windows, freezes and
// overdue exposures with the same memory.
func comparePlansWithoutMemory(g *rig, m *model, slots int) {
	g.t.Helper()
	defer compareKeptInput(g, m.day, slots)
	for name, plan := range map[string]propose{"rules.Quick": rules.Quick, "rules.Starting": rules.Starting, "the planner": g.s.plan} {
		for _, ahead := range []int64{0, 3, 0, 100} {
			day := m.day + ahead
			var plans [2][]rules.Upgrade
			for i, memory := range []*rules.Memory{rules.NewMemory(), g.s.state.planMemory} {
				in := g.s.state.plannerInput(day, slots)
				in.Memory = memory
				proposed := slices.Clone(plan(in))
				settled, faults := rules.Settle(in, proposed)
				if name == "rules.Quick" && len(faults) > 0 {
					g.t.Fatalf("day %d, %d slots: %v has faults %v", day, slots, proposed, faults)
				}
				plans[i] = slices.Clone(settled)
			}
			if !slices.Equal(plans[0], plans[1]) {
				g.t.Fatalf("%s, day %d, %d slots: %v without memory, %v with it", name, day, slots, plans[0], plans[1])
			}
			if broken := m.brokenRule(day, slots, g.s.state.upgradeViews(plans[1])); broken != "" {
				g.t.Fatalf("%s, day %d, %d slots: %s", name, day, slots, broken)
			}
		}
	}
}

// compareKeptInput checks that the input kept from earlier plans is what the state makes now:
// nothing was accepted without dropping it, and no plan has written to it.
func compareKeptInput(g *rig, day int64, slots int) {
	g.t.Helper()
	s := g.s.state
	kept := s.plannerInput(day, slots)
	// Not into the arrays that kept is in.
	s.planFleet, s.planRunning, s.planOpen = nil, nil, nil
	if made := s.plannerInput(day, slots); !reflect.DeepEqual(kept, made) {
		g.t.Fatalf("day %d, %d slots: planned with %+v, the state is %+v", day, slots, kept, made)
	}
}

// upgradeViews shows upgrades as an answer does.
func (s *state) upgradeViews(plan []rules.Upgrade) []wire.UpgradeView {
	views := make([]wire.UpgradeView, len(plan))
	for i, u := range plan {
		p := s.packages[u.Package]
		views[i] = wire.UpgradeView{DeploymentID: s.deployments[u.Deployment].id, Ecosystem: p.ecosystem,
			Package: p.name, Version: p.releases[u.Release].version.String()}
	}
	return views
}

// What a plan remembers of packages is told by their revisions: they change with what a search
// for upgrades depends on, and only then.
func TestRevisionsTellWhatAPlanMayRemember(t *testing.T) {
	g := newRig(t)
	g.releaseIn("wren", "libz", 0, "1.0.0", "1.1.0")
	g.want(g.releaseRequiring("app", "1.0.0", 0, libzIn("1.0.0", "2.0.0")), 201, "")
	g.releaseIn("wren", "other", 0, "1.0.0")
	g.scanAll("d1", 0, "wren app 1.0.0", "wren libz 1.0.0")
	g.scanAll("d2", 0, "wren libz 1.0.0")
	revisions := func() map[string]uint64 {
		in, found := g.s.state.plannerInput(0, 1), map[string]uint64{}
		for _, p := range in.Packages {
			found[p.Name] = p.Revision
		}
		return found
	}
	before := revisions()
	for _, c := range []struct {
		name   string
		change func()
		want   string // whose revision is another one
	}{
		{"nothing", func() {}, "[]"},
		{"a release", func() { g.releaseIn("wren", "libz", 0, "1.2.0") }, "[app libz]"},
		{"a release that nobody requires", func() { g.releaseIn("wren", "other", 0, "2.0.0") }, "[other]"},
		{"a yank", func() { g.yank("wren", "libz", "1.2.0", 0) }, "[libz]"},
		{"an advisory", func() { g.adviseIn("wren", "A1", "libz", `{"introduced":null,"fixed":"1.1.0"}`, 50, 0) }, "[libz]"},
		{"a flag", func() { g.flag("A1", 0) }, "[libz]"},
		{"a new package", func() { g.releaseIn("wren", "a", 0, "1.0.0") }, "[a app libz other]"},
		{"a scan", func() { g.scanAll("d1", 0, "wren app 1.0.0", "wren libz 1.1.0") }, "[]"},
		{"a change", func() { g.want(g.post(opsToken, "changes", "d1", `{"day":0,"criticality":5}`), 200, "") }, "[]"},
	} {
		c.change()
		after, changed := revisions(), []string{}
		for _, name := range slices.Sorted(maps.Keys(after)) {
			if after[name] != before[name] {
				changed = append(changed, name)
			}
		}
		if fmt.Sprint(changed) != c.want {
			t.Errorf("%s: %v have another revision, want %s", c.name, changed, c.want)
		}
		before = after
	}
}
