package api_test

// Every route with the real core behind it.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"exposure/internal/api"
	"exposure/internal/core"
)

const fleet = `{
 "teams":[{"team_id":"t1","token":"team1"},{"team_id":"t2","token":"team2"}],
 "deployments":[
  {"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0]},
  {"deployment_id":"d2","team_id":"t2","criticality":5,"windows":[0,3]}],
 "feed_token":"feed","scanner_token":"scan","ops_token":"ops"}`

type service struct {
	t    *testing.T
	dir  string
	core *core.Service
	http http.Handler
	keys int
}

func start(t *testing.T, dir string) *service {
	t.Helper()
	c, err := core.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &service{t: t, dir: dir, core: c, http: api.New(c)}
}

func fresh(t *testing.T) *service {
	s := start(t, t.TempDir())
	s.want(204, "", "POST", "/_test/reset", "", "", fleet)
	return s
}

// call sends one request; an empty token or key leaves its header out.
func (s *service) call(method, path, token, key, body string) (int, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	s.http.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// want checks the status and, for a refusal, the error code.
func (s *service) want(status int, code, method, path, token, key, body string) string {
	s.t.Helper()
	got, answer := s.call(method, path, token, key, body)
	var refusal struct {
		Error struct{ Code string } `json:"error"`
	}
	if answer != "" {
		if err := json.Unmarshal([]byte(answer), &refusal); err != nil {
			s.t.Errorf("%s %s: not JSON: %s", method, path, answer)
		}
	}
	if got != status || refusal.Error.Code != code {
		s.t.Errorf("%s %s %s as %q: got %d %s, want %d %s", method, path, body, token, got, answer, status, code)
	}
	return answer
}

// post is a POST with a fresh key.
func (s *service) post(status int, code, path, token, body string) string {
	s.t.Helper()
	s.keys++
	return s.want(status, code, "POST", path, token, fmt.Sprintf("key-%d", s.keys), body)
}

func (s *service) get(status int, code, path, token string) string {
	s.t.Helper()
	return s.want(status, code, "GET", path, token, "", "")
}

func same(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if json.Unmarshal([]byte(got), &g) != nil || json.Unmarshal([]byte(want), &w) != nil ||
		fmt.Sprint(g) != fmt.Sprint(w) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func release(version string, day int) string {
	return fmt.Sprintf(`{"package":"libz","version":%q,"day":%d}`, version, day)
}

const advisory = `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":75,"likelihood":120,"day":0}`

func scan(version string, day int) string {
	return fmt.Sprintf(`{"day":%d,"packages":[{"package":"libz","version":%q}]}`, day, version)
}

// exposed is a fleet in which d1 and d2 run a version that A1 covers.
func exposed(t *testing.T) *service {
	s := fresh(t)
	s.post(201, "", "/releases", "feed", release("1.0.0", 0))
	s.post(201, "", "/releases", "feed", release("1.2.0", 0))
	s.post(201, "", "/advisories", "feed", advisory)
	s.post(200, "", "/deployments/d1/scans", "scan", scan("1.0.0", 0))
	s.post(200, "", "/deployments/d2/scans", "scan", scan("1.0.0", 0))
	return s
}

func TestEveryAnswer(t *testing.T) {
	s := fresh(t)
	same(t, s.get(200, "", "/health", ""), `{"status":"ok"}`)
	same(t, s.post(201, "", "/releases", "feed", release("1.0.0", 0)),
		`{"release":{"ecosystem":"plain","package":"libz","version":"1.0.0","day":0,"requires":[]}}`)
	s.post(201, "", "/releases", "feed", release("1.2.0", 0))
	same(t, s.post(201, "", "/advisories", "feed", advisory),
		`{"advisory":{"advisory_id":"A1","ecosystem":"plain","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":75,"likelihood":120,"published_day":0,"exploited_day":null,"amended_day":null,"withdrawn_day":null}}`)
	same(t, s.get(200, "", "/deployments/d1", "team1"),
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[],"last_scan_day":null}}`)
	same(t, s.get(200, "", "/exposures", "ops"), `{"exposures":[],"has_more":false}`)
	same(t, s.post(200, "", "/deployments/d1/scans", "scan", scan("1.0.0", 0)),
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[{"ecosystem":"plain","package":"libz","version":"1.0.0"}],"last_scan_day":0}}`)
	same(t, s.get(200, "", "/exposures", "team1"),
		`{"exposures":[{"deployment_id":"d1","advisory_id":"A1","ecosystem":"plain","package":"libz","version":"1.0.0","via":["libz"],"opened_day":0,"fix_by":30,"exploited":false,"overdue":false,"accepted_until":null}],"has_more":false}`)
	same(t, s.post(201, "", "/plans", "ops", `{"day":0,"slots":1}`),
		`{"plan":{"day":0,"slots":1,"upgrades":[{"deployment_id":"d1","ecosystem":"plain","package":"libz","version":"1.2.0"}]}}`)
	same(t, s.get(200, "", "/summary", "ops"),
		`{"day":0,"open_exposures":1,"overdue":0,"exploited_open":0,"risk":225}`)
	s.post(200, "", "/advisories/A1/exploited", "feed", `{"day":1}`)
	same(t, s.get(200, "", "/summary", "ops"),
		`{"day":1,"open_exposures":1,"overdue":0,"exploited_open":1,"risk":2250}`)
	if a := s.get(200, "", "/advisories/A1", "ops"); !strings.Contains(a, `"exploited_day":1`) {
		t.Error(a)
	}
	s.post(200, "", "/deployments/d1/changes", "ops", `{"day":31,"criticality":5,"windows":[1,4]}`)
	same(t, s.get(200, "", "/summary", "ops"),
		`{"day":31,"open_exposures":1,"overdue":1,"exploited_open":1,"risk":18750}`)
	same(t, s.post(200, "", "/tokens", "ops", `{"team_id":"t1","token":"team1b","day":31}`),
		`{"token":{"team_id":"t1","day":31}}`)
	s.get(401, "unauthenticated", "/deployments/d1", "team1")
	s.get(200, "", "/deployments/d1", "team1b")
	s.post(200, "", "/tokens", "ops", `{"role":"feed","token":"feed2","day":31}`)
	s.post(401, "unauthenticated", "/releases", "feed", release("1.3.0", 31))
	s.post(201, "", "/releases", "feed2", release("1.3.0", 31))
}

func TestOrderOfChecks(t *testing.T) {
	s := exposed(t)
	bad := `{"nonsense":1}`
	for _, c := range []struct{ path, allowed, other string }{
		{"/releases", "feed", "ops"}, {"/advisories", "feed", "scan"},
		{"/advisories/A1/exploited", "feed", "team1"}, {"/deployments/d1/scans", "scan", "feed"},
		{"/deployments/d1/changes", "ops", "team1"}, {"/tokens", "ops", "feed"}, {"/plans", "ops", "scan"},
		{"/yanks", "feed", "ops"}, {"/freezes", "ops", "scan"}, {"/freezes", "team1", "feed"},
	} {
		s.post(401, "unauthenticated", c.path, "", bad)
		s.post(401, "unauthenticated", c.path, "nobody", bad)
		s.post(403, "forbidden", c.path, c.other, bad)
		s.post(422, "validation_failed", c.path, c.allowed, bad)
		s.post(422, "validation_failed", c.path, c.allowed, "")
		s.post(422, "validation_failed", c.path, c.allowed, "[]")
	}
	// No key at all.
	s.want(422, "validation_failed", "POST", "/releases", "feed", "", release("9.0.0", 0))
	s.want(422, "validation_failed", "POST", "/releases", "feed", strings.Repeat("k", 201), release("9.0.0", 0))
	// An unknown id in the path comes before the body.
	s.post(404, "not_found", "/advisories/nope/exploited", "feed", bad)
	s.post(404, "not_found", "/deployments/nope/scans", "scan", bad)
	s.post(404, "not_found", "/deployments/nope/changes", "ops", bad)
	s.get(404, "not_found", "/deployments/nope", "ops")
	s.get(404, "not_found", "/advisories/nope", "ops")
	s.get(404, "not_found", "/deployments/d2", "team1")
	s.get(403, "forbidden", "/advisories/A1", "team1")
	s.get(403, "forbidden", "/summary", "team1")
	s.get(403, "forbidden", "/deployments/d1", "feed")
	s.get(403, "forbidden", "/exposures", "scan")
	s.get(401, "unauthenticated", "/exposures?limit=0", "")
}

func TestStateChecks(t *testing.T) {
	s := exposed(t)
	s.post(409, "already_released", "/releases", "feed", release("1.0.0", 0))
	s.post(409, "already_exists", "/advisories", "feed", advisory)
	s.post(409, "unknown_release", "/deployments/d1/scans", "scan", scan("7.0.0", 0))
	s.post(200, "", "/advisories/A1/exploited", "feed", `{"day":5}`)
	s.post(409, "already_exploited", "/advisories/A1/exploited", "feed", `{"day":5}`)
	s.post(409, "stale_time", "/advisories/A1/exploited", "feed", `{"day":4}`)
	s.post(409, "stale_time", "/releases", "feed", release("1.0.0", 4))
	s.post(404, "not_found", "/tokens", "ops", `{"team_id":"t9","token":"ops","day":5}`)
	s.post(409, "token_taken", "/tokens", "ops", `{"team_id":"t1","token":"ops","day":5}`)
	s.post(201, "", "/plans", "ops", `{"day":7,"slots":0}`)
	s.post(409, "already_planned", "/plans", "ops", `{"day":7,"slots":3}`)
	// A refusal does not raise the day.
	s.post(409, "unknown_release", "/deployments/d1/scans", "scan", scan("7.0.0", 900))
	s.post(201, "", "/releases", "feed", release("1.3.0", 7))
}

func TestExposuresPages(t *testing.T) {
	s := exposed(t)
	first := s.get(200, "", "/exposures?limit=1", "ops")
	if !strings.Contains(first, `"d1"`) || !strings.Contains(first, `"has_more":true`) {
		t.Error(first)
	}
	next := s.get(200, "", "/exposures?limit=1&after=d1%2FA1", "ops")
	if !strings.Contains(next, `"d2"`) || !strings.Contains(next, `"has_more":false`) {
		t.Error(next)
	}
	if own := s.get(200, "", "/exposures", "team2"); strings.Contains(own, `"d1"`) {
		t.Error(own)
	}
	if one := s.get(200, "", "/exposures?deployment_id=d2", "ops"); strings.Contains(one, `"d1"`) {
		t.Error(one)
	}
	s.get(404, "not_found", "/exposures?deployment_id=d2", "team1")
	s.get(404, "not_found", "/exposures?deployment_id=nope&limit=0", "ops")
	s.get(404, "not_found", "/exposures?deployment_id=", "ops")
	s.get(422, "validation_failed", "/exposures?limit=501", "ops")
	s.get(422, "validation_failed", "/exposures?after=d1", "ops")
}

func TestRetries(t *testing.T) {
	s := fresh(t)
	body := release("1.0.0", 3)
	first := s.want(201, "", "POST", "/releases", "feed", "k", body)
	s.post(201, "", "/releases", "feed", release("1.1.0", 9))
	// The same value written another way, after the day has moved on.
	again := s.want(201, "", "POST", "/releases", "feed", "k", ` {"day":3, "version":"1.0.0","package":"libz"} `)
	if again != first {
		t.Errorf("retry answered %s, first %s", again, first)
	}
	s.want(409, "idempotency_key_reuse", "POST", "/releases", "feed", "k", release("1.0.1", 9))
	s.want(409, "idempotency_key_reuse", "POST", "/advisories", "feed", "k", advisory)
	// A refusal is repeated too, even once the state would allow the request.
	early := s.want(409, "unknown_release", "POST", "/deployments/d1/scans", "scan", "e", scan("2.0.0", 9))
	s.post(201, "", "/releases", "feed", release("2.0.0", 9))
	if late := s.want(409, "unknown_release", "POST", "/deployments/d1/scans", "scan", "e", scan("2.0.0", 9)); late != early {
		t.Errorf("retry answered %s, first %s", late, early)
	}
	// Keys belong to the caller, not to the token.
	s.post(200, "", "/tokens", "ops", `{"role":"feed","token":"feed2","day":9}`)
	if moved := s.want(201, "", "POST", "/releases", "feed2", "k", body); moved != first {
		t.Errorf("after a new token: %s", moved)
	}
}

// What is refused before the key is looked at does not use the key up.
func TestEarlyRefusalsLeaveTheKey(t *testing.T) {
	s := fresh(t)
	good := release("1.0.0", 0)
	s.want(401, "unauthenticated", "POST", "/releases", "nobody", "k", good)
	s.want(403, "forbidden", "POST", "/releases", "ops", "k", good)
	s.want(422, "validation_failed", "POST", "/releases", "feed", "k", `{"nonsense":1}`)
	first := s.want(201, "", "POST", "/releases", "feed", "k", good)
	// A later bad body gets its own refusal and leaves the recorded answer alone.
	s.want(422, "validation_failed", "POST", "/releases", "feed", "k", `{}`)
	s.want(409, "idempotency_key_reuse", "POST", "/releases", "feed", "k", release("1.0.1", 0))
	if again := s.want(201, "", "POST", "/releases", "feed", "k", good); again != first {
		t.Errorf("retry answered %s, first %s", again, first)
	}
	s.want(404, "not_found", "POST", "/deployments/nope/scans", "scan", "s", scan("1.0.0", 0))
	s.want(200, "", "POST", "/deployments/d1/scans", "scan", "s", scan("1.0.0", 0))
}

// Everything decided from the key check on is recorded: stale_time and the unknown team too.
func TestLateRefusalsAreRepeated(t *testing.T) {
	s := fresh(t)
	s.post(201, "", "/releases", "feed", release("1.0.0", 9))
	old := s.want(409, "stale_time", "POST", "/releases", "feed", "old", release("2.0.0", 1))
	if again := s.want(409, "stale_time", "POST", "/releases", "feed", "old", release("2.0.0", 1)); again != old {
		t.Errorf("retry answered %s, first %s", again, old)
	}
	team := `{"team_id":"t9","token":"n","day":9}`
	s.want(404, "not_found", "POST", "/tokens", "ops", "t", team)
	s.want(409, "idempotency_key_reuse", "POST", "/tokens", "ops", "t", `{"team_id":"t1","token":"n","day":9}`)
	s.want(404, "not_found", "POST", "/tokens", "ops", "t", team)
}

// Everything readable, to compare two services.
func (s *service) everything() string {
	var b strings.Builder
	for _, path := range []string{"/summary", "/exposures?limit=500", "/deployments/d1", "/deployments/d2", "/advisories/A1"} {
		_, body := s.call("GET", path, "ops", "", "")
		b.WriteString(body + "\n")
	}
	return b.String()
}

func history(t *testing.T) (*service, string) {
	s := exposed(t)
	s.post(200, "", "/advisories/A1/exploited", "feed", `{"day":2}`)
	s.post(200, "", "/deployments/d2/changes", "ops", `{"day":40,"criticality":1}`)
	s.post(200, "", "/tokens", "ops", `{"role":"scanner","token":"scan2","day":40}`)
	plan := s.want(201, "", "POST", "/plans", "ops", "the-plan", `{"day":42,"slots":2}`)
	return s, plan
}

func (s *service) continues(before, plan string) {
	s.t.Helper()
	if after := s.everything(); after != before {
		s.t.Errorf("state differs:\n%s\nwas:\n%s", after, before)
	}
	if again := s.want(201, "", "POST", "/plans", "ops", "the-plan", `{"day":42,"slots":2}`); again != plan {
		s.t.Errorf("retry answered %s, first %s", again, plan)
	}
	s.post(409, "already_planned", "/plans", "ops", `{"day":42,"slots":2}`)
	s.post(401, "unauthenticated", "/deployments/d1/scans", "scan", scan("1.2.0", 42))
	s.post(200, "", "/deployments/d1/scans", "scan2", scan("1.2.0", 42))
}

func TestRestartKeepsEverything(t *testing.T) {
	s, plan := history(t)
	before := s.everything()
	// No Close: a killed process gets no chance to.
	start(t, s.dir).continues(before, plan)
}

func TestExportImport(t *testing.T) {
	s, plan := history(t)
	before := s.everything()
	_, document := s.call("GET", "/_test/export", "", "", "")

	other := start(t, t.TempDir())
	other.want(204, "", "POST", "/_test/import", "", "", document)
	// What an import brought must survive a restart too.
	restarted := start(t, other.dir)
	restarted.continues(before, plan)

	// A client that parses and writes the document again must not spoil it.
	var parsed any
	if err := json.Unmarshal([]byte(document), &parsed); err != nil {
		t.Fatal(err)
	}
	rewritten, _ := json.MarshalIndent(parsed, "", "  ")
	start(t, t.TempDir()).want(204, "", "POST", "/_test/import", "", "", string(rewritten))

	for _, junk := range []string{"", "{}", "[]", `{"a":1}`, "nonsense", document[:len(document)/2]} {
		s.want(422, "validation_failed", "POST", "/_test/import", "", "", junk)
	}
	if after := s.everything(); after != before {
		t.Error("a refused import changed the state")
	}
}

func TestResetReplaces(t *testing.T) {
	s, _ := history(t)
	s.want(422, "validation_failed", "POST", "/_test/reset", "", "", `{}`)
	s.get(200, "", "/summary", "ops")
	s.want(204, "", "POST", "/_test/reset", "", "", fleet)
	same(t, s.get(200, "", "/summary", "ops"), `{"day":0,"open_exposures":0,"overdue":0,"exploited_open":0,"risk":0}`)
	s.get(404, "not_found", "/advisories/A1", "ops")
	// Keys of before the reset mean nothing now.
	s.want(201, "", "POST", "/plans", "ops", "the-plan", `{"day":0,"slots":1}`)
}
