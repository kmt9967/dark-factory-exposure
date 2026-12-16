package core

import (
	"fmt"
	"testing"

	"exposure/internal/rules"
)

// Scans that come late, and what was known before they came.

// lateRig has d1 exposed to A1 (versions below 1.1.0) as told by the scans, and day 20 reached.
func lateRig(t *testing.T, scans map[int]string) *rig {
	t.Helper()
	g := newRig(t)
	g.release("libz", 0, "1.0.0", "1.0.1", "1.1.0")
	g.adviseRange("A1", "libz", `{"introduced":null,"fixed":"1.1.0"}`, 50, 1)
	for day := range 21 {
		if v, ok := scans[day]; ok {
			g.scan("d1", v, day)
		}
	}
	g.want(g.post(opsToken, "changes", "d1", `{"day":20,"criticality":3}`), 200, "")
	return g
}

// A late scan counts from its moment until the deployment's next scan.
func TestALateScanTellsOfTheDaysUntilTheNextScan(t *testing.T) {
	for name, c := range map[string]struct {
		scans       map[int]string
		late        string
		day         int
		before, now map[int64][]string // by the day read
	}{
		"makes a gap": {
			scans: map[int]string{5: "1.0.0", 15: "1.0.1"}, late: "1.1.0", day: 8,
			before: map[int64][]string{4: nil, 5: {"A1 5 1.0.0"}, 8: {"A1 5 1.0.0"}, 14: {"A1 5 1.0.0"}, 15: {"A1 5 1.0.1"}, 20: {"A1 5 1.0.1"}},
			now:    map[int64][]string{4: nil, 5: {"A1 5 1.0.0"}, 7: {"A1 5 1.0.0"}, 8: nil, 14: nil, 15: {"A1 15 1.0.1"}, 20: {"A1 15 1.0.1"}},
		},
		"fills a gap": { // but for the moment of the scan before it on its day

			scans: map[int]string{5: "1.0.0", 8: "1.1.0", 15: "1.0.1"}, late: "1.0.1", day: 8,
			before: map[int64][]string{7: {"A1 5 1.0.0"}, 8: nil, 14: nil, 15: {"A1 15 1.0.1"}},
			now:    map[int64][]string{7: {"A1 5 1.0.0"}, 8: {"A1 8 1.0.1"}, 14: {"A1 8 1.0.1"}, 15: {"A1 8 1.0.1"}, 20: {"A1 8 1.0.1"}},
		},
		"opens earlier": {
			scans: map[int]string{15: "1.0.0"}, late: "1.0.0", day: 9,
			before: map[int64][]string{9: nil, 14: nil, 15: {"A1 15 1.0.0"}},
			now:    map[int64][]string{8: nil, 9: {"A1 9 1.0.0"}, 14: {"A1 9 1.0.0"}, 15: {"A1 9 1.0.0"}},
		},
		"is the last": {
			scans: map[int]string{5: "1.0.0"}, late: "", day: 10,
			before: map[int64][]string{9: {"A1 5 1.0.0"}, 10: {"A1 5 1.0.0"}, 20: {"A1 5 1.0.0"}},
			now:    map[int64][]string{9: {"A1 5 1.0.0"}, 10: nil, 20: nil},
		},
		"changes the version only": {
			scans: map[int]string{5: "1.0.0", 15: "1.0.0"}, late: "1.0.1", day: 10,
			before: map[int64][]string{12: {"A1 5 1.0.0"}, 15: {"A1 5 1.0.0"}},
			now:    map[int64][]string{9: {"A1 5 1.0.0"}, 12: {"A1 5 1.0.1"}, 15: {"A1 5 1.0.0"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := lateRig(t, c.scans)
			for day, want := range c.before {
				g.wantOn(day, want...)
			}
			g.scan("d1", c.late, c.day)
			g.want(g.post(opsToken, "changes", "d1", `{"day":21,"criticality":3}`), 200, "")
			g.checkAlways(func() {
				t.Helper()
				for day, want := range c.now {
					g.wantOn(day, want...)
					g.wantKnown(day, 20, want...) // it came on day 20
				}
				for day, want := range c.before {
					g.wantKnown(day, max(day, 19), map[bool][]string{true: want, false: c.now[day]}[day < 20]...)
				}
			})
		})
	}
}

// What a late scan tells is judged by what the advisory was at each moment.
func TestALateScanMeetsTheAdvisoriesOfItsDays(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0", "1.1.0")
	g.adviseRange("A1", "libz", `{"introduced":null,"fixed":"1.1.0"}`, 50, 10)
	g.want(g.post(feedToken, "amendments", "A1", `{"day":13,"ranges":[{"introduced":"1.1.0","fixed":null}]}`), 200, "")
	g.want(g.post(feedToken, "amendments", "A1", `{"day":15,"ranges":[{"introduced":null,"fixed":null}]}`), 200, "")
	g.want(g.post(feedToken, "withdrawal", "A1", `{"day":18}`), 200, "")
	g.scan("d1", "1.0.0", 8)
	g.checkAlways(func() {
		t.Helper()
		for day, want := range map[int64][]string{8: nil, 9: nil, 10: {"A1 10 1.0.0"}, 12: {"A1 10 1.0.0"}, 13: nil, 14: nil, 15: {"A1 15 1.0.0"}, 17: {"A1 15 1.0.0"}, 18: nil} {
			g.wantOn(day, want...)
		}
	})
}

// Where an amendment closed an exposure and a scan opened another, a late scan can tell that there
// was one all along.
func TestALateScanJoinsTwoExposures(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0", "1.1.0")
	g.adviseRange("A1", "libz", `{"introduced":null,"fixed":null}`, 50, 1)
	g.scan("d1", "1.0.0", 5)
	g.want(g.post(feedToken, "amendments", "A1", `{"day":10,"ranges":[{"introduced":"1.1.0","fixed":null}]}`), 200, "")
	g.scan("d1", "1.1.0", 15)
	g.want(g.post(opsToken, "changes", "d1", `{"day":20,"criticality":3}`), 200, "")
	g.scan("d1", "1.1.0", 8)
	g.want(g.post(opsToken, "changes", "d1", `{"day":21,"criticality":3}`), 200, "")
	g.checkAlways(func() {
		t.Helper()
		g.wantOn(7, "A1 5 1.0.0")
		g.wantOn(12, "A1 5 1.1.0")
		g.wantOn(21, "A1 5 1.1.0")
		g.wantKnown(8, 19, "A1 5 1.0.0")
		g.wantKnown(12, 19)
		g.wantKnown(16, 19, "A1 15 1.1.0")
		g.wantKnown(16, 20, "A1 5 1.1.0")
	})
}

// Requests of one day count in the order they were accepted, whenever that was.
func TestAmongThoseOfOneDayTheLastAcceptedCounts(t *testing.T) {
	g := lateRig(t, map[int]string{5: "1.0.0", 6: "1.0.0", 7: "1.1.0"})
	g.scan("d1", "1.1.0", 6) // after the other one of day 6, before that of day 7
	g.wantOn(5, "A1 5 1.0.0")
	g.wantOn(6)
	g.scan("d1", "1.0.1", 6)
	g.checkAlways(func() {
		t.Helper()
		g.wantOn(6, "A1 6 1.0.1") // it closed and opened again within day 6
		g.wantOn(7)
	})
}

func TestWhenAScanIsTooLate(t *testing.T) {
	g := lateRig(t, map[int]string{20: "1.0.0"})
	g.want(g.post(scannerToken, "scans", "d1", `{"day":5,"packages":[]}`), 409, "stale_time")
	// It shows the deployment as it is now, and does not raise the highest day.
	late := `{"day":6,"packages":[{"package":"libz","version":"1.1.0"}]}`
	answer := `{"deployment":{"deployment_id":"%s","team_id":"%s","criticality":%d,"windows":%s,"packages":[{"ecosystem":"plain","package":"libz","version":"%s"}],"last_scan_day":%d}}`
	first := g.postKey(scannerToken, "scans", "d1", "late", late)
	g.body(first, 200, fmt.Sprintf(answer, "d1", "t1", 3, "[0]", "1.0.0", 20))
	g.body(g.post(scannerToken, "scans", "d2", late), 200, fmt.Sprintf(answer, "d2", "t2", 5, "[3,0]", "1.1.0", 6))
	g.body(g.read("/deployments/d1?as_of=19"), 200, fmt.Sprintf(answer, "d1", "t1", 3, "[0]", "1.1.0", 6))
	g.want(g.post(opsToken, "changes", "d1", `{"day":19,"criticality":3}`), 409, "stale_time")
	// Only what is released now counts, so a release of a later day will do.
	g.release("libz", 20, "2.0.0")
	g.want(g.post(scannerToken, "scans", "d2", `{"day":7,"packages":[{"package":"libz","version":"2.0.0"}]}`), 200, "")
	g.want(g.post(scannerToken, "scans", "d2", `{"day":7,"packages":[{"package":"libz","version":"3.0.0"}]}`), 409, "unknown_release")
	g.scan("d1", "", 21)
	g.checkAlways(func() {
		t.Helper()
		g.body(g.postKey(scannerToken, "scans", "d1", "late", late), 200, string(first.Body))
		g.want(g.post(scannerToken, "scans", "d1", late), 409, "stale_time") // day 21 has come
	})
}

// known is judged after as_of, and means nothing without it.
func TestWhichDaysCanHaveBeenKnown(t *testing.T) {
	g := lateRig(t, nil)
	for path, status := range map[string]int{
		"as_of=5&known=5": 200, "as_of=5&known=20": 200, "as_of=0&known=0": 200, "as_of=20&known=20": 200,
		"as_of=5&known=4": 422, "as_of=5&known=21": 422, "known=20": 422, "as_of=21&known=21": 422, "as_of=5": 200, "": 200,
	} {
		for _, what := range []string{"/summary", "/exposures"} {
			if r := g.read(what + "?" + path); r.Status != status {
				t.Errorf("%s?%s: %d %s", what, path, r.Status, r.Body)
			}
		}
	}
}

// The planner is told of the last plans and of how late scans come.
func TestThePlannerHearsHowPlansWent(t *testing.T) {
	var in rules.Input
	listen := func(given *rules.Input) []rules.Upgrade { in = *given; return rules.Starting(given) }
	g := planRig(t, listen)
	first := g.planned(`{"day":7,"slots":1}`)
	g.planned(`{"day":14,"slots":0}`)
	g.scan("d1", "1.0.0", 12)
	check := func(day, slots int, plans ...int64) {
		t.Helper()
		g.planned(fmt.Sprintf(`{"day":%d,"slots":%d}`, day, slots))
		var days []int64
		for _, p := range in.Recent {
			days = append(days, p.Day)
		}
		if fmt.Sprint(days) != fmt.Sprint(plans) {
			t.Errorf("on day %d told of the plans of %v, want %v", day, days, plans)
		}
	}
	check(21, 0, 7, 14)
	if len(first) != 1 || len(in.Recent[0].Upgrades) != 1 {
		t.Fatalf("planned %v, told of %+v", first, in.Recent)
	}
	if u := in.Recent[0].Upgrades[0]; g.s.state.deployments[u.Deployment].id != first[0].DeploymentID ||
		g.s.state.packages[u.Package].releases[u.Release].version.String() != first[0].Version {
		t.Errorf("told of %+v, planned %+v", u, first[0])
	}
	if in.ScanLags[2] != 1 || in.ScanLags[0] == 0 {
		t.Errorf("told of lags %v", in.ScanLags)
	}
	lags := in.ScanLags
	g.restart()
	g.s.plan = listen
	check(22, 0, 14, 21)
	g.reimport()
	g.s.plan = listen
	g.scan("d1", "1.2.0", 22) // the fleet is built anew
	check(23, 0, 14, 21, 22)
	if lags[0]++; in.ScanLags != lags {
		t.Errorf("told of lags %v, want %v", in.ScanLags, lags)
	}
}
