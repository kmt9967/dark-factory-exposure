package core

import (
	"fmt"
	"testing"

	"exposure/internal/wire"
)

// wantOn checks what was open at the end of a day, as "advisory opened_day version".
func (g *rig) wantOn(day int64, want ...string) {
	g.t.Helper()
	g.wantAt(wire.Moment{AsOf: &day}, want)
}

// wantKnown checks the same as it was known on a day.
func (g *rig) wantKnown(day, known int64, want ...string) {
	g.t.Helper()
	g.wantAt(wire.Moment{AsOf: &day, Known: &known}, want)
}

func (g *rig) wantAt(at wire.Moment, want []string) {
	g.t.Helper()
	var got []string
	for _, e := range decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Moment: at})).Exposures {
		got = append(got, fmt.Sprintf("%s %d %s", e.AdvisoryID, e.OpenedDay, e.Version))
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		known := "now"
		if at.Known != nil {
			known = fmt.Sprint("on day ", *at.Known)
		}
		g.t.Errorf("end of day %d, known %s: %v, want %v", *at.AsOf, known, got, want)
	}
}

// The last request of a day decides what it ended with: what opens and closes on one day was
// never there, and what closes and opens again is new.
func TestADayIsToldByItsLastRequest(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0", "1.1.0", "1.2.0")
	g.advise("A1", 90, 1)
	g.scan("d1", "1.0.0", 2)
	g.scan("d1", "1.2.0", 2) // opened and closed on day 2
	g.scan("d1", "1.0.0", 4)
	g.scan("d1", "1.1.0", 4)
	g.scan("d1", "1.2.0", 6)
	g.scan("d1", "1.0.0", 6) // closed and opened again on day 6
	g.scan("d1", "", 9)
	g.scan("d1", "1.1.0", 11)
	g.want(g.post(opsToken, "changes", "d1", `{"day":11,"criticality":1}`), 200, "")
	g.want(g.post(opsToken, "changes", "d1", `{"day":11,"criticality":4}`), 200, "")
	check := func() {
		t.Helper()
		for day, want := range [][]string{
			3: nil, 4: {"A1 4 1.1.0"}, 5: {"A1 4 1.1.0"}, 6: {"A1 6 1.0.0"}, 8: {"A1 6 1.0.0"}, 9: nil, 10: nil, 11: {"A1 11 1.1.0"},
		} {
			if day != 7 {
				g.wantOn(int64(day), want...)
			}
		}
		day := int64(8)
		g.body(g.s.Summary(opsToken, wire.Moment{AsOf: &day}, ""), 200, `{"day":8,"open_exposures":1,"overdue":0,"exploited_open":0,"risk":270}`)
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()
}

// as_of is judged after who asks, what exists and how the other parameters are written.
func TestWhichDaysCanBeRead(t *testing.T) {
	g := newRig(t)
	g.release("libz", 5, "1.0.0")
	first, last, after := int64(0), int64(5), int64(6)
	for _, day := range []*int64{nil, &first, &last} {
		g.want(g.s.Summary(opsToken, wire.Moment{AsOf: day}, ""), 200, "")
		g.want(g.s.Deployment(team1, "d1", day, ""), 200, "")
		g.want(g.s.Exposures(team1, wire.ExposureQuery{Limit: 1, Moment: wire.Moment{AsOf: day}}), 200, "")
	}
	for _, c := range []struct {
		asOf    *int64
		problem string
	}{{&after, ""}, {nil, "as_of is not a day"}} {
		g.want(g.s.Summary("nobody", wire.Moment{AsOf: c.asOf}, c.problem), 401, "unauthenticated")
		g.want(g.s.Summary(team1, wire.Moment{AsOf: c.asOf}, c.problem), 403, "forbidden")
		g.want(g.s.Summary(opsToken, wire.Moment{AsOf: c.asOf}, c.problem), 422, "validation_failed")
		g.want(g.s.Deployment(team1, "d2", c.asOf, c.problem), 404, "not_found")
		g.want(g.s.Deployment(team1, "d1", c.asOf, c.problem), 422, "validation_failed")
		q := wire.ExposureQuery{Limit: 1, Moment: wire.Moment{AsOf: c.asOf}, Problem: c.problem}
		g.want(g.s.Exposures(team1, q), 422, "validation_failed")
		q.DeploymentID = "d2"
		g.want(g.s.Exposures(team1, q), 404, "not_found")
	}
}
