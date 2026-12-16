package core

import (
	"fmt"
	"sync"
	"testing"

	"exposure/internal/wire"
)

const release100 = `{"package":"libz","version":"1.0.0","day":5}`

// §4: each request below fails every check from its own on, so the code shows which came first.
func TestChecksAreMadeInOrder(t *testing.T) {
	g := newRig(t)
	g.release("libz", 5, "1.0.0")
	g.advise("A1", 50, 5)
	g.flag("A1", 5)
	g.postKey(feedToken, "releases", "", "used", `{"package":"used","version":"1.0.0","day":5}`)
	g.postKey(scannerToken, "scans", "d1", "used", `{"packages":[],"day":5}`)
	bad := `{"day":-1}`
	unreleased := `{"day":%d,"packages":[{"package":"libz","version":"9.9.9"}]}`

	g.want(g.postKey("nobody", "plans", "", "", bad), 401, "unauthenticated")
	g.want(g.postKey("", "plans", "", "", bad), 401, "unauthenticated")
	g.want(g.postKey(scannerToken, "exploited", "none", "", bad), 403, "forbidden")
	g.want(g.postKey(team1, "scans", "d2", "", bad), 403, "forbidden")
	g.want(g.postKey(feedToken, "exploited", "none", "", bad), 404, "not_found")
	g.want(g.postKey(scannerToken, "scans", "none", "used", bad), 404, "not_found")
	g.want(g.postKey(scannerToken, "scans", "d1", "used", bad), 422, "validation_failed")
	g.want(g.postKey(scannerToken, "scans", "d1", "", fmt.Sprintf(unreleased, 4)), 422, "validation_failed")
	g.want(g.postKey(scannerToken, "scans", "d1", "used", fmt.Sprintf(unreleased, 4)), 409, "idempotency_key_reuse")
	g.want(g.postKey(scannerToken, "scans", "d1", "new", fmt.Sprintf(unreleased, 4)), 409, "stale_time")
	g.want(g.postKey(scannerToken, "scans", "d1", "newer", fmt.Sprintf(unreleased, 5)), 409, "unknown_release")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":4}`), 409, "stale_time")
	g.want(g.post(feedToken, "exploited", "A1", `{"day":5}`), 409, "already_exploited")
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t9","token":"team-1","day":4}`), 409, "stale_time")
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t9","token":"team-1","day":5}`), 404, "not_found")
}

// §5: who may do what.
func TestCallersMayDoOnlyTheirOwn(t *testing.T) {
	g := newRig(t)
	may := map[string]string{"releases": feedToken, "advisories": feedToken, "exploited": feedToken,
		"scans": scannerToken, "changes": opsToken, "tokens": opsToken, "plans": opsToken}
	tokens := []string{feedToken, scannerToken, opsToken, team1}
	for what, owner := range may {
		for _, token := range tokens {
			if got := g.post(token, what, "x", `{}`).Status; (got == 403) == (token == owner) {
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
		got := [5]int{status(g.s.Deployment(c.token, "d1")), status(g.s.Deployment(c.token, "d2")),
			status(g.s.Exposures(c.token, q)), status(g.s.Advisory(c.token, "none")),
			status(g.s.Summary(c.token))}
		if want := [5]int{c.own, c.others, c.exposures, c.advisory, c.risk}; got != want {
			t.Errorf("%s: %v, want %v", c.token, got, want)
		}
	}
	g.want(g.s.Deployment(opsToken, "none"), 404, "not_found")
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
	g.body(g.s.Summary(opsToken), 200, `{"day":5,"open_exposures":0,"overdue":0,"exploited_open":0,"risk":0}`)
	g.release("libz", 5, "1.0.1")
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.2","day":4}`), 409, "stale_time")
}

func TestAnswersHaveTheSpecifiedForm(t *testing.T) {
	g := newRig(t)
	g.body(g.post(feedToken, "releases", "", release100), 201,
		`{"release":{"package":"libz","version":"1.0.0","day":5}}`)
	g.body(g.s.Deployment(team2, "d2"), 200, `{"deployment":{"deployment_id":"d2","team_id":"t2",`+
		`"criticality":5,"windows":[3,0],"packages":[],"last_scan_day":null}}`)
	advisory := `{"advisory":{"advisory_id":"A1","package":"later","ranges":[{"introduced":null,"fixed":"1.2.0"}],` +
		`"severity":75,"likelihood":120,"published_day":6,"exploited_day":%s}}`
	g.body(g.post(feedToken, "advisories", "", `{"advisory_id":"A1","package":"later",
		"ranges":[{"introduced":null,"fixed":"1.2.0"}],"severity":75,"likelihood":120,"day":6}`),
		201, fmt.Sprintf(advisory, "null"))
	g.body(g.post(feedToken, "exploited", "A1", `{"day":9}`), 200, fmt.Sprintf(advisory, "9"))
	g.body(g.s.Advisory(opsToken, "A1"), 200, fmt.Sprintf(advisory, "9"))
	g.release("aaa", 9, "2.0.0")
	scanned := `{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":%d,"windows":%s,"packages":` +
		`[{"package":"aaa","version":"2.0.0"},{"package":"libz","version":"1.0.0"}],"last_scan_day":10}}`
	g.body(g.post(scannerToken, "scans", "d1", `{"day":10,"packages":[{"package":"libz","version":"1.0.0"},
		{"package":"aaa","version":"2.0.0"}]}`), 200, fmt.Sprintf(scanned, 3, "[0]"))
	g.body(g.post(opsToken, "changes", "d1", `{"day":11,"criticality":4}`), 200, fmt.Sprintf(scanned, 4, "[0]"))
	g.body(g.post(opsToken, "changes", "d1", `{"day":11,"windows":[6,1]}`), 200, fmt.Sprintf(scanned, 4, "[6,1]"))
	g.body(g.s.Deployment(team1, "d1"), 200, fmt.Sprintf(scanned, 4, "[6,1]"))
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
		g.want(g.s.Deployment(team1, "d1"), 401, "unauthenticated")
		g.want(g.s.Deployment("team-1b", "d1"), 200, "")
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()
}

// §12 in all its sentences.
func TestRepeatsGetTheFirstAnswer(t *testing.T) {
	g := newRig(t)
	first := g.postKey(feedToken, "releases", "", "k", release100)
	refused := g.postKey(feedToken, "releases", "", "r", release100) // already released
	g.want(refused, 409, "already_released")
	early := g.postKey(feedToken, "exploited", "A1", "e", `{"day":5}`) // A1 comes later
	g.want(early, 404, "not_found")
	forbidden := g.postKey(feedToken, "plans", "", "f", `{"day":5,"slots":1}`)
	invalid := g.postKey(feedToken, "releases", "", "i", `{"day":5}`)

	g.release("libz", 50, "1.1.0")
	g.advise("A1", 50, 50)

	check := func(token string) {
		t.Helper()
		same := func(got, want wire.Response) {
			t.Helper()
			if got.Status != want.Status || string(got.Body) != string(want.Body) {
				t.Errorf("repeat got %d %s, first %d %s", got.Status, got.Body, want.Status, want.Body)
			}
		}
		same(g.postKey(token, "releases", "", "k", release100), first)
		same(g.postKey(token, "releases", "", "k", `{ "day":5, "version":"1.0.0", "package":"libz" }`), first)
		same(g.postKey(token, "releases", "", "r", release100), refused)
		same(g.postKey(token, "exploited", "A1", "e", `{"day":5}`), early)
		same(g.postKey(token, "plans", "", "f", `{"day":5,"slots":1}`), forbidden)
		same(g.postKey(token, "releases", "", "i", `{"day":5}`), invalid)
		for key, body := range map[string]string{"k": `{"package":"libz","version":"1.0.1","day":60}`,
			"i": release100, "f": release100} {
			g.want(g.postKey(token, "releases", "", key, body), 409, "idempotency_key_reuse")
		}
		g.want(g.postKey(token, "exploited", "A1", "k", `{"day":60}`), 409, "idempotency_key_reuse")
		g.want(g.postKey(scannerToken, "scans", "d1", "k", `{"day":0,"packages":[]}`), 409, "stale_time")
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

func TestAKeyUsedByManyAtOnceWorksOnce(t *testing.T) {
	g := newRig(t)
	var all sync.WaitGroup
	got := make([]wire.Response, 50)
	for i := range got {
		all.Add(1)
		go func() {
			defer all.Done()
			got[i] = g.postKey(opsToken, "plans", "", "once", `{"day":3,"slots":2}`)
			g.s.Summary(opsToken)
			g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 10})
		}()
	}
	all.Wait()
	for _, r := range got {
		g.body(r, 201, string(got[0].Body))
	}
}
