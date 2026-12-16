package core

import (
	"fmt"
	"testing"

	"exposure/internal/wire"
)

// Amendments, withdrawals, flags that come late, and accepted risk.

// checkAlways runs a check now, after a restart and after an export and import.
func (g *rig) checkAlways(check func()) {
	g.t.Helper()
	check()
	g.restart()
	check()
	g.reimport()
	check()
}

// wantRead checks the fields of the only exposure that a reading shows, or that it shows none
// for "".
func (g *rig) wantRead(path, want string) {
	g.t.Helper()
	got := ""
	for _, e := range decode[wire.ExposuresBody](g, g.read(path)).Exposures {
		accepted := "no"
		if e.AcceptedUntil != nil {
			accepted = fmt.Sprint(*e.AcceptedUntil)
		}
		got += fmt.Sprintf("%s opened %d fix %d exploited %t overdue %t accepted %s", e.AdvisoryID, e.OpenedDay, e.FixBy, e.Exploited, e.Overdue, accepted)
	}
	if got != want {
		g.t.Errorf("%s: %q, want %q", path, got, want)
	}
}

// The records of an advisory say what it is now; the exposures of a day, what it was then.
func TestAnAmendmentHoldsFromItsDayOn(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0", "1.1.0", "1.2.0")
	g.adviseRange("A1", "libz", `{"introduced":"1.0.0","fixed":"1.1.0"}`, 50, 1)
	g.scan("d1", "1.0.0", 2)
	g.body(g.post(feedToken, "amendments", "A1", `{"day":5,"severity":95}`), 200,
		`{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.1.0"}],`+
			`"severity":95,"likelihood":7,"published_day":1,"exploited_day":null,"amended_day":5,"withdrawn_day":null}}`)
	g.want(g.post(feedToken, "amendments", "A1", `{"day":7,"ranges":[{"introduced":"1.1.0","fixed":null}]}`), 200, "")
	g.want(g.post(feedToken, "amendments", "A1", `{"day":9,"ranges":[{"introduced":null,"fixed":"1.1.0"}]}`), 200, "")
	last := `{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"libz","ranges":[{"introduced":null,"fixed":"1.1.0"}],` +
		`"severity":95,"likelihood":7,"published_day":1,"exploited_day":null,"amended_day":12,"withdrawn_day":%s}}`
	// One that changes nothing is an amendment too.
	g.body(g.post(feedToken, "amendments", "A1", `{"day":12,"severity":95}`), 200, fmt.Sprintf(last, "null"))
	g.body(g.post(feedToken, "withdrawal", "A1", `{"day":14}`), 200, fmt.Sprintf(last, "14"))
	g.checkAlways(func() {
		t.Helper()
		g.body(g.s.Advisory(opsToken, "A1"), 200, fmt.Sprintf(last, "14"))
		g.wantRead("/exposures?as_of=1", "")
		g.wantRead("/exposures?as_of=4", "A1 opened 2 fix 92 exploited false overdue false accepted no")
		g.wantRead("/exposures?as_of=6", "A1 opened 2 fix 9 exploited false overdue false accepted no") // the same exposure
		g.wantRead("/exposures?as_of=7", "")
		g.wantRead("/exposures?as_of=13", "A1 opened 9 fix 16 exploited false overdue false accepted no") // another one
		g.wantRead("/exposures?as_of=14", "")
		g.wantRead("/exposures", "")
		g.body(g.read("/summary?as_of=6"), 200, `{"day":6,"open_exposures":1,"overdue":0,"exploited_open":0,"risk":285}`)
	})
	g.scan("d2", "1.0.0", 14) // it exposes nothing that comes later
	g.wantRead("/exposures", "")
}

// What is refused, and which refusal comes first.
func TestWhatCannotBeRevised(t *testing.T) {
	g := newRig(t)
	g.release("libz", 4, "1.0.0")
	g.advise("A1", 50, 4)
	g.advise("A2", 50, 4)
	g.scan("d1", "1.0.0", 5)
	g.want(g.post(feedToken, "amendments", "A9", `{"day":-1}`), 404, "not_found")
	g.want(g.post(scannerToken, "amendments", "A9", `{"day":5,"severity":1}`), 403, "forbidden")
	for _, body := range []string{
		`{"day":5}`, `{"severity":5}`, `{"day":5,"severity":null}`, `{"day":5,"severity":101}`, `{"day":5,"ranges":[]}`, `{"day":5,"ranges":null}`,
		`{"day":5,"severity":1,"likelihood":3}`, `{"day":5,"ranges":[{"introduced":"01.0.0","fixed":null}]}`,
		`{"day":5,"ranges":[{"introduced":"1.0.0","fixed":"1.0.0"}],"severity":1}`,
	} {
		// The key is not used up, so a corrected request may carry it.
		if r := g.postKey(feedToken, "amendments", "A1", "same", body); r.Status != 422 {
			t.Errorf("%s: %d %s", body, r.Status, r.Body)
		}
	}
	first := g.postKey(feedToken, "amendments", "A1", "same", `{"day":5,"severity":60}`)
	g.want(first, 200, "")
	for _, body := range []string{`{}`, `{"day":5,"severity":1}`, `{"day":5,"why":""}`} {
		if r := g.post(feedToken, "withdrawal", "A1", body); r.Status != 422 {
			t.Errorf("%s: %d %s", body, r.Status, r.Body)
		}
	}
	for _, since := range []string{"null", "-1", "6", `"4"`, "4.5"} {
		g.want(g.post(feedToken, "exploited", "A1", `{"day":5,"since":`+since+`}`), 422, "validation_failed")
	}
	g.want(g.post(feedToken, "exploited", "A1", `{"day":5,"since":3}`), 409, "before_publication")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":5,"since":4}`), 200, "")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":5,"since":3}`), 409, "already_exploited")
	g.want(g.post(feedToken, "withdrawal", "A1", `{"day":4}`), 409, "stale_time")
	g.want(g.post(feedToken, "withdrawal", "A1", `{"day":5}`), 200, "")
	g.want(g.post(feedToken, "withdrawal", "A1", `{"day":4}`), 409, "stale_time")
	g.want(g.post(feedToken, "withdrawal", "A1", `{"day":5}`), 409, "withdrawn")
	g.want(g.post(feedToken, "amendments", "A1", `{"day":5,"severity":1}`), 409, "withdrawn")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":5,"since":3}`), 409, "withdrawn")
	g.body(g.postKey(feedToken, "amendments", "A1", "same", `{"severity":60,"day":5}`), 200, string(first.Body))
	g.want(g.postKey(feedToken, "amendments", "A1", "same", `{"day":5,"severity":61}`), 409, "idempotency_key_reuse")
	g.want(g.postKey(feedToken, "amendments", "A2", "same", `{"day":5,"severity":60}`), 409, "idempotency_key_reuse")
}

// A flag tells of days before its own, but not what was known on them.
func TestAnExploitIsFoundLate(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0")
	g.advise("A1", 50, 1)
	g.scan("d1", "1.0.0", 2)
	g.want(g.post(opsToken, "changes", "d1", `{"day":20,"criticality":1}`), 200, "")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":20,"since":10}`), 200, "")
	g.want(g.post(opsToken, "changes", "d1", `{"day":21,"criticality":1}`), 200, "")
	g.checkAlways(func() {
		t.Helper()
		plain, exploited := "A1 opened 2 fix 92 exploited false overdue false accepted no", "A1 opened 2 fix 92 exploited true overdue false accepted no"
		g.wantRead("/exposures?as_of=9", plain)
		g.wantRead("/exposures?as_of=10", exploited)
		g.wantRead("/exposures?as_of=10&known=19", plain)
		g.wantRead("/exposures?as_of=10&known=20", exploited)
		g.body(g.read("/summary?as_of=15"), 200, `{"day":15,"open_exposures":1,"overdue":0,"exploited_open":1,"risk":1500}`)
		g.body(g.read("/summary?as_of=15&known=15"), 200, `{"day":15,"open_exposures":1,"overdue":0,"exploited_open":0,"risk":150}`)
	})
}

// An accepted exposure is open and exploited as before, but neither overdue nor a risk.
func TestRiskIsAcceptedUntilADay(t *testing.T) {
	g := newRig(t)
	g.release("libz", 0, "1.0.0")
	g.advise("A1", 95, 0)
	g.scan("d1", "1.0.0", 0)
	g.flag("A1", 1)
	accept := func(day, until int) wire.Response {
		return g.post(team1, "acceptances", "", fmt.Sprintf(`{"deployment_id":"d1","advisory_id":"A1","until":%d,"day":%d}`, until, day))
	}
	g.body(accept(10, 20), 201, `{"acceptance":{"deployment_id":"d1","advisory_id":"A1","from":10,"until":20}}`)
	g.want(accept(12, 15), 201, "")
	g.scan("d1", "", 13) // an acceptance outlives the exposure it was made for
	g.scan("d1", "1.0.0", 14)
	g.want(accept(21, 21), 201, "")
	g.want(g.post(opsToken, "changes", "d1", `{"day":22,"criticality":3}`), 200, "")
	g.checkAlways(func() {
		t.Helper()
		g.wantRead("/exposures?as_of=9", "A1 opened 0 fix 7 exploited true overdue true accepted no")
		g.wantRead("/exposures?as_of=10", "A1 opened 0 fix 7 exploited true overdue false accepted 20")
		g.wantRead("/exposures?as_of=12", "A1 opened 0 fix 7 exploited true overdue false accepted 20")
		g.wantRead("/exposures?as_of=20", "A1 opened 14 fix 21 exploited true overdue false accepted 20")
		g.wantRead("/exposures?as_of=21", "A1 opened 14 fix 21 exploited true overdue false accepted 21")
		g.wantRead("/exposures", "A1 opened 14 fix 21 exploited true overdue true accepted no")
		g.body(g.read("/summary?as_of=10"), 200, `{"day":10,"open_exposures":1,"overdue":0,"exploited_open":1,"risk":0}`)
		g.body(g.read("/summary"), 200, `{"day":22,"open_exposures":1,"overdue":1,"exploited_open":1,"risk":14250}`)
	})
}

func TestWhatCannotBeAccepted(t *testing.T) {
	g := newRig(t)
	g.release("libz", 5, "1.0.0")
	g.advise("A1", 50, 5)
	g.scan("d1", "1.0.0", 5)
	body := func(d, a, until, day string) string {
		return fmt.Sprintf(`{"deployment_id":%s,"advisory_id":%s,"until":%s,"day":%s}`, d, a, until, day)
	}
	for _, c := range []struct {
		token, d, a, until, day string
		status                  int
		code                    string
	}{
		{feedToken, `"d1"`, `"A1"`, "9", "5", 403, "forbidden"},
		{scannerToken, `"d1"`, `"A1"`, "9", "-1", 403, "forbidden"},
		{team1, `"d9"`, `"A1"`, "4", "5", 422, "validation_failed"},
		{team1, `"d1"`, `"A1"`, "null", "5", 422, "validation_failed"},
		{team1, `null`, `"A1"`, "5", "5", 422, "validation_failed"},
		{team1, `"d1"`, `7`, "5", "5", 422, "validation_failed"},
		{team1, `"d9"`, `"A1"`, "9", "4", 409, "stale_time"},
		{team1, `"d9"`, `"A9"`, "9", "5", 404, "not_found"},
		{team2, `"d1"`, `"A1"`, "9", "5", 404, "not_found"},
		{team1, `"d1"`, `"A9"`, "9", "5", 409, "not_exposed"},
		{team1, `"d3"`, `"A1"`, "9", "5", 409, "not_exposed"},
		{opsToken, `"d2"`, `"A1"`, "9", "5", 409, "not_exposed"},
		{opsToken, `"d1"`, `"A1"`, "5", "5", 201, ""},
	} {
		if r := g.post(c.token, "acceptances", "", body(c.d, c.a, c.until, c.day)); r.Status != c.status {
			t.Errorf("%+v: %d %s", c, r.Status, r.Body)
		} else {
			g.want(r, c.status, c.code)
		}
	}
	// A refusal is an answer, which the key repeats after the exposure has opened.
	refused := g.postKey(team1, "acceptances", "", "k", body(`"d3"`, `"A1"`, "9", "5"))
	g.scan("d3", "1.0.0", 5)
	g.body(g.postKey(team1, "acceptances", "", "k", body(`"d3"`, `"A1"`, "9", "5")), 409, string(refused.Body))
	g.want(g.post(team1, "acceptances", "", body(`"d3"`, `"A1"`, "9", "5")), 201, "")
}
