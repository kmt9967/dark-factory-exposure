package core

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"exposure/internal/wire"
)

const release100 = `{"package":"libz","version":"1.0.0","day":5}`

// §4: each request below fails every check from its own on, so the code shows which came first.
func TestChecksAreMadeInOrder(t *testing.T) {
	g := newRig(t)
	g.release("libz", 20, "1.0.0")
	g.advise("A1", 50, 20)
	g.flag("A1", 20)
	g.postKey(feedToken, "releases", "", "used", `{"package":"used","version":"1.0.0","day":20}`)
	g.postKey(scannerToken, "scans", "d1", "used", `{"packages":[],"day":20}`)
	bad := `{"day":-1}`
	unreleased := `{"day":%d,"packages":[{"package":"libz","version":"9.9.9"}]}`

	g.want(g.postKey("nobody", "plans", "", "", bad), 401, "unauthenticated")
	g.want(g.postKey("", "plans", "", "", bad), 401, "unauthenticated")
	g.want(g.postKey(scannerToken, "exploited", "none", "", bad), 403, "forbidden")
	g.want(g.postKey(team1, "scans", "d2", "", bad), 403, "forbidden")
	g.want(g.postKey(feedToken, "exploited", "none", "", bad), 404, "not_found")
	g.want(g.postKey(scannerToken, "scans", "none", "used", bad), 404, "not_found")
	g.want(g.postKey(scannerToken, "scans", "d1", "used", bad), 422, "validation_failed")
	g.want(g.postKey(scannerToken, "scans", "d1", "", fmt.Sprintf(unreleased, 5)), 422, "validation_failed")
	g.want(g.postKey(scannerToken, "scans", "d1", "used", fmt.Sprintf(unreleased, 5)), 409, "idempotency_key_reuse")
	g.want(g.postKey(scannerToken, "scans", "d1", "new", fmt.Sprintf(unreleased, 5)), 409, "stale_time")
	g.want(g.postKey(scannerToken, "scans", "d1", "newer", fmt.Sprintf(unreleased, 20)), 409, "unknown_release")
	g.want(g.postKey(scannerToken, "scans", "d1", "newest", fmt.Sprintf(unreleased, 6)), 409, "unknown_release") // late, not stale
	g.want(g.post(feedToken, "exploited", "A1", `{"day":19}`), 409, "stale_time")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":20}`), 409, "already_exploited")
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t9","token":"team-1","day":19}`), 409, "stale_time")
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t9","token":"team-1","day":20}`), 404, "not_found")
}

// §5: who may do what.
func TestCallersMayDoOnlyTheirOwn(t *testing.T) {
	g := newRig(t)
	may := map[string][]string{"releases": {feedToken}, "advisories": {feedToken}, "exploited": {feedToken},
		"yanks": {feedToken}, "scans": {scannerToken}, "changes": {opsToken}, "tokens": {opsToken},
		"plans": {opsToken}, "freezes": {opsToken, team1}}
	tokens := []string{feedToken, scannerToken, opsToken, team1}
	for what, owners := range may {
		for _, token := range tokens {
			if got := g.post(token, what, "x", `{}`).Status; (got == 403) == slices.Contains(owners, token) {
				t.Errorf("%s calling %s: %d", token, what, got)
			}
		}
	}
	status := func(r wire.Response) int { return r.Status }
	q := wire.ExposureQuery{Limit: 1}
	for _, c := range []struct {
		token                                  string
		own, others, exposures, advisory, risk int
	}{
		{"nobody", 401, 401, 401, 401, 401},
		{feedToken, 403, 403, 403, 403, 403},
		{scannerToken, 403, 403, 403, 403, 403},
		{team1, 200, 404, 200, 403, 403},
		{opsToken, 200, 200, 200, 404, 200},
	} {
		got := [5]int{status(g.s.Deployment(c.token, "d1", nil, "")), status(g.s.Deployment(c.token, "d2", nil, "")),
			status(g.s.Exposures(c.token, q)), status(g.s.Advisory(c.token, "none")),
			status(g.s.Summary(c.token, wire.Moment{}, ""))}
		if want := [5]int{c.own, c.others, c.exposures, c.advisory, c.risk}; got != want {
			t.Errorf("%s: %v, want %v", c.token, got, want)
		}
	}
	g.want(g.s.Deployment(opsToken, "none", nil, ""), 404, "not_found")
}

// §3: the highest day rises only with a 200 or 201, and the same day is not stale.
func TestOnlyAcceptedRequestsMoveTheDay(t *testing.T) {
	g := newRig(t)
	g.want(g.post(feedToken, "releases", "", release100), 201, "")
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.0","day":90}`), 409, "already_released")
	g.want(g.post(scannerToken, "scans", "d1", `{"day":91,"packages":[{"package":"no","version":"1.0.0"}]}`), 409, "unknown_release")
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t9","token":"x","day":92}`), 404, "not_found")
	g.want(g.post(scannerToken, "scans", "none", `{"day":93,"packages":[]}`), 404, "not_found")
	g.want(g.post(feedToken, "plans", "", `{"day":94,"slots":1}`), 403, "forbidden")
	g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, `{"day":5,"open_exposures":0,"overdue":0,"exploited_open":0,"risk":0}`)
	g.release("libz", 5, "1.0.1")
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.2","day":4}`), 409, "stale_time")
}

func TestAnswersHaveTheSpecifiedForm(t *testing.T) {
	g := newRig(t)
	g.body(g.post(feedToken, "releases", "", release100), 201,
		`{"release":{"ecosystem":"plain","package":"libz","version":"1.0.0","day":5,"requires":[]}}`)
	g.body(g.s.Deployment(team2, "d2", nil, ""), 200, `{"deployment":{"deployment_id":"d2","team_id":"t2",`+
		`"criticality":5,"windows":[3,0],"packages":[],"last_scan_day":null}}`)
	advisory := `{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"later","ranges":[{"introduced":null,"fixed":"1.2.0"}],` +
		`"severity":75,"likelihood":120,"published_day":6,"exploited_day":%s,"amended_day":null,"withdrawn_day":null}}`
	g.body(g.post(feedToken, "advisories", "", `{"advisory_id":"A1","package":"later",
		"ranges":[{"introduced":null,"fixed":"1.2.0"}],"severity":75,"likelihood":120,"day":6}`),
		201, fmt.Sprintf(advisory, "null"))
	g.body(g.post(feedToken, "exploited", "A1", `{"day":9}`), 200, fmt.Sprintf(advisory, "9"))
	g.body(g.s.Advisory(opsToken, "A1"), 200, fmt.Sprintf(advisory, "9"))
	g.release("aaa", 9, "2.0.0")
	scanned := `{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":%d,"windows":%s,"packages":` +
		`[{"ecosystem":"plain","package":"aaa","version":"2.0.0"},{"ecosystem":"plain","package":"libz","version":"1.0.0"}],"last_scan_day":10}}`
	g.body(g.post(scannerToken, "scans", "d1", `{"day":10,"packages":[{"package":"libz","version":"1.0.0"},
		{"package":"aaa","version":"2.0.0"}]}`), 200, fmt.Sprintf(scanned, 3, "[0]"))
	g.body(g.post(opsToken, "changes", "d1", `{"day":11,"criticality":4}`), 200, fmt.Sprintf(scanned, 4, "[0]"))
	g.body(g.post(opsToken, "changes", "d1", `{"day":11,"windows":[6,1]}`), 200, fmt.Sprintf(scanned, 4, "[6,1]"))
	g.body(g.s.Deployment(team1, "d1", nil, ""), 200, fmt.Sprintf(scanned, 4, "[6,1]"))
	g.body(g.post(opsToken, "tokens", "", `{"team_id":"t1","token":"n","day":12}`), 200, `{"token":{"team_id":"t1","day":12}}`)
	g.body(g.post(opsToken, "tokens", "", `{"role":"feed","token":"m","day":12}`), 200, `{"token":{"role":"feed","day":12}}`)
	g.body(g.post(opsToken, "plans", "", `{"day":12,"slots":3}`), 201, `{"plan":{"day":12,"slots":3,"upgrades":[]}}`)
	g.want(g.post(opsToken, "plans", "", `{"day":12,"slots":4}`), 409, "already_planned")
}

// §5: a token that any caller holds or has held is taken; the old one is unknown.
func TestTokensAreReplacedAndNeverReused(t *testing.T) {
	g := newRig(t)
	give := func(body string) wire.Response { return g.post(opsToken, "tokens", "", body) }
	g.want(give(`{"role":"feed","token":"feed-2","day":0}`), 200, "")
	g.want(g.post(feedToken, "releases", "", release100), 401, "unauthenticated")
	g.want(g.post("feed-2", "releases", "", release100), 201, "")
	g.want(give(`{"team_id":"t1","token":"team-1b","day":5}`), 200, "")
	check := func() {
		t.Helper()
		for _, taken := range []string{"feed-token", "feed-2", "team-1", "team-1b", "team-2", "ops-token"} {
			g.want(give(fmt.Sprintf(`{"role":"scanner","token":%q,"day":5}`, taken)), 409, "token_taken")
		}
		g.want(g.s.Deployment(team1, "d1", nil, ""), 401, "unauthenticated")
		g.want(g.s.Deployment("team-1b", "d1", nil, ""), 200, "")
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()
}

// §12: every answer from the key check on is repeated, also a refusal, whatever has changed since.
func TestRepeatsGetTheFirstAnswer(t *testing.T) {
	g := newRig(t)
	type call struct{ token, what, id, key, body string }
	calls := []call{
		{feedToken, "releases", "", "k", release100},
		{feedToken, "releases", "", "taken", release100},
		{feedToken, "releases", "", "stale", `{"package":"libz","version":"1.0.1","day":4}`},
		{scannerToken, "scans", "d1", "early", `{"day":5,"packages":[{"package":"libz","version":"1.1.0"}]}`},
		{opsToken, "tokens", "", "team", `{"team_id":"t9","token":"x","day":5}`},
		{opsToken, "tokens", "", "held", `{"team_id":"t1","token":"team-2","day":5}`},
		{opsToken, "plans", "", "plan", `{"day":5,"slots":1}`},
		{opsToken, "plans", "", "again", `{"day":5,"slots":2}`},
	}
	codes := []string{"", "already_released", "stale_time", "unknown_release", "not_found", "token_taken", "", "already_planned"}
	first := make([]wire.Response, len(calls))
	for i, c := range calls {
		first[i] = g.postKey(c.token, c.what, c.id, c.key, c.body)
		g.want(first[i], first[i].Status, codes[i])
	}
	g.release("libz", 50, "1.1.0") // so "early" would be accepted now

	check := func(feedNow string) {
		t.Helper()
		for i, c := range calls {
			if c.token == feedToken {
				c.token = feedNow
			}
			g.body(g.postKey(c.token, c.what, c.id, c.key, c.body), first[i].Status, string(first[i].Body))
			// Another body is refused, and that refusal does not replace the first answer.
			g.want(g.postKey(c.token, c.what, c.id, c.key, differentBody[c.what]), 409, "idempotency_key_reuse")
			g.body(g.postKey(c.token, c.what, c.id, c.key, c.body), first[i].Status, string(first[i].Body))
		}
		g.body(g.postKey(feedNow, "releases", "", "k", `{ "day":5, "version":"1.0.0", "package":"libz" }`), 201, string(first[0].Body))
		g.want(g.postKey(opsToken, "changes", "d1", "plan", `{"day":60,"criticality":1}`), 409, "idempotency_key_reuse")
	}
	check(feedToken)
	g.want(g.post(opsToken, "tokens", "", `{"role":"feed","token":"feed-2","day":50}`), 200, "")
	check("feed-2")
	g.restart()
	check("feed-2")
	g.reimport()
	check("feed-2")
	g.reset(smallFleet)
	g.want(g.postKey(feedToken, "releases", "", "k", `{"package":"other","version":"1.0.0","day":0}`), 201, "")
}

var differentBody = map[string]string{
	"releases": `{"package":"other","version":"3.0.0","day":60}`,
	"scans":    `{"day":60,"packages":[]}`,
	"tokens":   `{"team_id":"t2","token":"new","day":60}`,
	"plans":    `{"day":60,"slots":0}`,
}

func TestKeysBelongToTheirCaller(t *testing.T) {
	g := newRig(t)
	g.want(g.postKey(feedToken, "releases", "", "same", release100), 201, "")
	g.want(g.postKey(scannerToken, "scans", "d1", "same", `{"day":5,"packages":[]}`), 200, "")
	g.want(g.postKey(opsToken, "plans", "", "same", `{"day":5,"slots":0}`), 201, "")
}

// §4: what fails before the key is looked at leaves the key unused, so the caller may put the
// cause right and send the same key again, also after a restart.
func TestEarlyRefusalsLeaveTheKeyUnused(t *testing.T) {
	for name, pause := range map[string]func(*rig){
		"at once": func(*rig) {}, "after a restart": (*rig).restart, "after an import": (*rig).reimport,
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t)
			g.want(g.postKey("nobody", "releases", "", "K", release100), 401, "unauthenticated")
			g.want(g.postKey(feedToken, "plans", "", "K", `{"day":5,"slots":1}`), 403, "forbidden")
			g.want(g.postKey(feedToken, "releases", "", "K", `{"package":"libz","version":"bad","day":5}`), 422, "validation_failed")
			pause(g)
			first := g.postKey(feedToken, "releases", "", "K", release100)
			g.want(first, 201, "")
			g.body(g.postKey(feedToken, "releases", "", "K", release100), 201, string(first.Body))

			const flag = `{"day":5}`
			g.want(g.postKey(feedToken, "exploited", "A9", "F", flag), 404, "not_found")
			g.advise("A9", 50, 5)
			pause(g)
			flagged := g.postKey(feedToken, "exploited", "A9", "F", flag)
			g.want(flagged, 200, "")
			g.body(g.postKey(feedToken, "exploited", "A9", "F", flag), 200, string(flagged.Body))

			// Early refusals do not touch a used key either.
			g.want(g.postKey(feedToken, "releases", "", "K", `{"day":5}`), 422, "validation_failed")
			g.want(g.postKey(feedToken, "plans", "", "K", `{"day":5,"slots":1}`), 403, "forbidden")
			g.body(g.postKey(feedToken, "releases", "", "K", release100), 201, string(first.Body))
		})
	}
}

func TestAKeyUsedByManyAtOnceWorksOnce(t *testing.T) {
	g := newRig(t)
	var all sync.WaitGroup
	got := make([]wire.Response, 50)
	for i := range got {
		all.Add(1)
		go func() {
			defer all.Done()
			got[i] = g.postKey(opsToken, "plans", "", "once", `{"day":3,"slots":2}`)
			g.s.Summary(opsToken, wire.Moment{}, "")
			g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 10})
		}()
	}
	all.Wait()
	for _, r := range got {
		g.body(r, 201, string(got[0].Body))
	}
}
