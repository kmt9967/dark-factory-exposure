package core

import (
	"fmt"
	"reflect"
	"testing"

	"exposure/internal/wire"
)

func (g *rig) wantExposure(version string, opened, fixBy int64) {
	g.t.Helper()
	got := g.exposures()
	if len(got) != 1 || got[0].Version != version || got[0].OpenedDay != opened || got[0].FixBy != fixBy {
		g.t.Fatalf("got %+v, want one at %s, opened %d, fix by %d", got, version, opened, fixBy)
	}
}

func (g *rig) wantNone() {
	g.t.Helper()
	if got := g.exposures(); len(got) != 0 {
		g.t.Fatalf("got %+v, want none", got)
	}
}

// §9: an exposure opens through a scan or a publication, keeps its days while it holds, and is a
// new one after a gap.
func TestExposureLifeCycle(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.2.0", "0.9.0", "1.0.0", "1.1.0")
	g.scan("d1", "1.0.0", 1)
	g.wantNone()
	g.advise("A1", 90, 3)
	g.wantExposure("1.0.0", 3, 10)
	g.scan("d1", "1.1.0", 5) // another version inside the ranges
	g.wantExposure("1.1.0", 3, 10)
	g.flag("A1", 6)
	g.want(g.post(opsToken, "changes", "d1", `{"day":7,"criticality":1}`), 200, "")
	g.wantExposure("1.1.0", 3, 10)
	g.scan("d1", "1.2.0", 8)
	g.wantNone()
	g.scan("d1", "1.0.0", 8) // closed and opened again on one day
	g.wantExposure("1.0.0", 8, 15)
	g.scan("d1", "", 9)
	g.wantNone()
	g.scan("d1", "0.9.0", 10)
	g.wantNone()
	g.scan("d1", "1.1.0", 11)
	g.wantExposure("1.1.0", 11, 18)
	g.restart()
	g.wantExposure("1.1.0", 11, 18)
}

func TestAdvisoryMayComeBeforeItsPackage(t *testing.T) {
	g := newRig(t)
	g.advise("A1", 40, 2)
	g.release("libz", 4, "1.0.0")
	g.wantNone()
	g.scan("d1", "1.0.0", 6)
	g.wantExposure("1.0.0", 6, 96)
}

// §11: the weight, with the factors as of the highest accepted day.
func TestSummaryWeighsOpenExposures(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0")
	g.advise("A1", 90, 0)
	g.advise("A2", 10, 0)
	g.scan("d1", "1.0.0", 0) // criticality 3
	g.scan("d2", "1.0.0", 0) // criticality 5
	summary := func(day, overdue, exploited, risk int) {
		t.Helper()
		g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, fmt.Sprintf(
			`{"day":%d,"open_exposures":4,"overdue":%d,"exploited_open":%d,"risk":%d}`,
			day, overdue, exploited, risk))
	}
	summary(0, 0, 0, 800)
	g.flag("A2", 7) // day 7 is the fix-by day of A1: not overdue yet
	summary(7, 0, 2, 8*90+8*10*10)
	g.want(g.post(opsToken, "changes", "d2", `{"day":8,"criticality":1}`), 200, "")
	summary(8, 2, 2, 4*90*5+4*10*10)
}

func TestExposuresArePagedByTheirPairOfIDs(t *testing.T) {
	g := newRig(t)
	// "." and "-" sort before "/": joined texts would put d-1/... before d/...
	g.reset(`{"teams":[{"team_id":"t1","token":"team-1"},{"team_id":"t2","token":"team-2"}],"deployments":[
	 {"deployment_id":"d-1","team_id":"t1","criticality":1,"windows":[0]},
	 {"deployment_id":"d","team_id":"t2","criticality":1,"windows":[0]},
	 {"deployment_id":"D","team_id":"t1","criticality":1,"windows":[0]}],
	 "feed_token":"feed-token","scanner_token":"scanner-token","ops_token":"ops-token"}`)
	g.release("libz", 0, "1.0.0")
	for _, id := range []string{"a", "B", "a.b", "a-b"} {
		g.advise(id, 50, 0)
	}
	for _, id := range []string{"d", "d-1", "D"} {
		g.scan(id, "1.0.0", 0)
	}
	var want []string
	for _, d := range []string{"D", "d", "d-1"} {
		for _, a := range []string{"B", "a", "a-b", "a.b"} {
			want = append(want, d+"/"+a)
		}
	}
	page := func(token string, q wire.ExposureQuery) (ids []string, more bool) {
		t.Helper()
		body := decode[wire.ExposuresBody](g, g.s.Exposures(token, q))
		for _, e := range body.Exposures {
			ids = append(ids, e.DeploymentID+"/"+e.AdvisoryID)
		}
		return ids, body.HasMore
	}
	for limit := 1; limit <= 13; limit++ {
		var got []string
		q := wire.ExposureQuery{Limit: limit}
		for more := true; more; {
			var ids []string
			ids, more = page(opsToken, q)
			got = append(got, ids...)
			last := wire.ParseExposureQuery("after=" + ids[len(ids)-1])
			q.AfterDeployment, q.AfterAdvisory = last.AfterDeployment, last.AfterAdvisory
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("limit %d: %v, want %v", limit, got, want)
		}
	}
	for _, c := range []struct {
		token, query string
		want         []string
	}{
		{opsToken, "after=d/a-a", want[6:]}, // an id nobody has
		{opsToken, "after=c/z", want[4:]},   // a deployment nobody has
		{opsToken, "after=d-1/a.b", nil},
		{opsToken, "deployment_id=d", want[4:8]},
		{opsToken, "deployment_id=d&after=D/a", want[4:8]},
		{opsToken, "deployment_id=d&after=d/a", want[6:8]},
		{opsToken, "deployment_id=d&after=d-1/B", nil},
		{team1, "", append(append([]string{}, want[:4]...), want[8:]...)},
		{team2, "", want[4:8]},
	} {
		if got, _ := page(c.token, wire.ParseExposureQuery(c.query)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s ?%s: %v, want %v", c.token, c.query, got, c.want)
		}
	}
	g.want(g.s.Exposures(opsToken, wire.ParseExposureQuery("deployment_id=x&limit=0")), 404, "not_found")
	g.want(g.s.Exposures(team1, wire.ParseExposureQuery("deployment_id=d")), 404, "not_found")
	g.want(g.s.Exposures(opsToken, wire.ParseExposureQuery("deployment_id=d&limit=501")), 422, "validation_failed")
	g.want(g.s.Exposures("nobody", wire.ParseExposureQuery("limit=0")), 401, "unauthenticated")
	g.body(g.s.Exposures(opsToken, wire.ParseExposureQuery("after=z/z")), 200, `{"exposures":[],"has_more":false}`)
}

func TestFixByFollowsSeverity(t *testing.T) {
	for severity, days := range map[int]int64{100: 7, 90: 7, 89: 30, 70: 30, 69: 90, 40: 90, 39: 180, 0: 180} {
		if got := fixBy(1000, severity); got != 1000+days {
			t.Errorf("severity %d: fix by %d, want %d", severity, got, 1000+days)
		}
	}
}
