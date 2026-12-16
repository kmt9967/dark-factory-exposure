package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "exposure/internal/core"
	"exposure/internal/wire"
)

// recorder is a Core that remembers what the surface asked of it.
type recorder struct {
	call    string
	request wire.Request
	token   string
	id      string
	query   wire.ExposureQuery
	asOf    *int64
	at      wire.Moment
	problem string
	fleet   wire.Fleet
	doc     string
	err     error
	panics  bool
}

func (c *recorder) answer(call string) wire.Response {
	if c.panics {
		panic("broken")
	}
	c.call = call
	return wire.JSON(200, map[string]string{"call": call})
}

func (c *recorder) Execute(r wire.Request) wire.Response { c.request = r; return c.answer("execute") }
func (c *recorder) Deployment(t, id string, asOf *int64, problem string) wire.Response {
	c.token, c.id, c.asOf, c.problem = t, id, asOf, problem
	return c.answer("deployment")
}
func (c *recorder) Advisory(t, id string) wire.Response {
	c.token, c.id = t, id
	return c.answer("advisory")
}
func (c *recorder) Exposures(t string, q wire.ExposureQuery) wire.Response {
	c.token, c.query = t, q
	return c.answer("exposures")
}
func (c *recorder) Summary(t string, at wire.Moment, problem string) wire.Response {
	c.token, c.at, c.problem = t, at, problem
	return c.answer("summary")
}
func (c *recorder) Reset(f wire.Fleet) error { c.call, c.fleet = "reset", f; return c.err }
func (c *recorder) Export() ([]byte, error)  { c.call = "export"; return []byte(`{"d":1}`), c.err }
func (c *recorder) Import(doc []byte) error  { c.call, c.doc = "import", string(doc); return c.err }

func send(c Core, method, target, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	New(c).ServeHTTP(w, r)
	return w
}

// refused checks the one error shape.
func refused(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	err := json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != status || err != nil || body.Error.Code != code || body.Error.Message == "" ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("got %d %q %s, want %d %s", w.Code, w.Header().Get("Content-Type"), w.Body, status, code)
	}
}

func TestPosts(t *testing.T) {
	cases := []struct {
		target, body string
		op           wire.Op
		id           string
	}{
		{"/releases", `{"package":"a","version":"1.0.0","day":0}`, wire.OpRelease, ""},
		{"/advisories", `{"advisory_id":"A1","package":"a","ranges":[{"introduced":null,"fixed":null}],"severity":1,"likelihood":1,"day":0}`, wire.OpAdvisory, ""},
		{"/advisories/A%3A1/exploited", `{"day":0}`, wire.OpExploited, "A:1"},
		{"/deployments/d1/scans", `{"day":0,"packages":[]}`, wire.OpScan, "d1"},
		{"/deployments/d%2F1/changes", `{"day":0,"criticality":1}`, wire.OpChange, "d/1"},
		{"/tokens", `{"role":"feed","token":"n","day":0}`, wire.OpToken, ""},
		{"/plans", `{"day":0,"slots":1}`, wire.OpPlan, ""},
		{"/advisories/A%3A1/amendments", `{"day":0,"severity":1}`, wire.OpAmend, "A:1"},
		{"/advisories/A1/withdrawal", `{"day":0}`, wire.OpWithdraw, "A1"},
		{"/acceptances", `{"deployment_id":"d1","advisory_id":"A1","until":1,"day":0}`, wire.OpAccept, ""},
	}
	for _, c := range cases {
		core := &recorder{}
		send(core, "POST", c.target, c.body, "Authorization", "Bearer tok en", "Idempotency-Key", "k1")
		r := core.request
		if core.call != "execute" || r.Op != c.op || r.PathID != c.id || r.Token != "tok en" ||
			r.Key != "k1" || r.Problem != "" || r.Body == nil {
			t.Errorf("%s: got %+v", c.target, r)
		}
	}
}

// The surface never answers 422 itself for these: 401, 403 and 404 come first.
func TestBadPostsReachTheCore(t *testing.T) {
	for name, body := range map[string]string{"invalid": `{`, "too large": strings.Repeat(" ", maxRequestBody+1)} {
		core := &recorder{}
		send(core, "POST", "/plans", body)
		if core.call != "execute" || core.request.Problem == "" || core.request.Body != nil || core.request.Token != "" {
			t.Errorf("%s: got %s %+v", name, core.call, core.request)
		}
	}
}

func TestPathIsPartOfTheFingerprint(t *testing.T) {
	of := func(target string) [32]byte {
		core := &recorder{}
		send(core, "POST", target, `{"day":0,"criticality":1}`)
		return core.request.Fingerprint
	}
	if of("/deployments/d1/changes") == of("/deployments/d2/changes") {
		t.Error("different ids, same fingerprint")
	}
	if of("/deployments/d1/changes") != of("/deployments/%64%31/changes") {
		t.Error("an encoded id is the same id")
	}
}

func TestGets(t *testing.T) {
	core := &recorder{}
	send(core, "GET", "/deployments/d%3A1", "", "Authorization", "bearer t")
	if core.call != "deployment" || core.id != "d:1" || core.token != "t" {
		t.Errorf("deployment: %+v", core)
	}
	send(core, "GET", "/advisories/A1", "", "Authorization", "Basic t")
	if core.call != "advisory" || core.id != "A1" || core.token != "" {
		t.Errorf("advisory: %+v", core)
	}
	send(core, "GET", "/exposures?limit=2&after=d1/A1", "", "Authorization", "Bearer t")
	if core.call != "exposures" || core.query != (wire.ExposureQuery{Limit: 2, AfterDeployment: "d1", AfterAdvisory: "A1"}) {
		t.Errorf("exposures: %+v", core.query)
	}
	send(core, "GET", "/summary", "")
	if core.call != "summary" {
		t.Errorf("summary: %+v", core)
	}
	send(core, "GET", "/summary?as_of=3&known=5", "")
	if core.at.AsOf == nil || *core.at.AsOf != 3 || core.at.Known == nil || *core.at.Known != 5 || core.problem != "" {
		t.Errorf("summary of what was known: %+v %q", core.at, core.problem)
	}
	send(core, "GET", "/summary?known=5", "")
	if core.problem == "" {
		t.Error("known without as_of was let through")
	}
	send(core, "GET", "/deployments/d1?as_of=3&known=x", "")
	if core.problem != "" || core.asOf == nil || *core.asOf != 3 {
		t.Errorf("a deployment has no known: %q", core.problem)
	}
	if w := send(core, "GET", "/health", ""); w.Code != 200 {
		t.Errorf("health: %d", w.Code)
	}
}

func TestUnknownRoutes(t *testing.T) {
	for _, c := range [][2]string{
		{"GET", "/"}, {"GET", "/nothing"}, {"GET", "/health/"}, {"GET", "//health"}, {"HEAD", "/health"},
		{"POST", "/health"}, {"GET", "/releases"}, {"PUT", "/releases"}, {"DELETE", "/deployments/d1"},
		{"POST", "/exposures"}, {"GET", "/deployments"}, {"GET", "/deployments//scans"},
		{"POST", "/deployments//scans"}, {"GET", "/deployments/d1/scans"},
		{"POST", "/deployments/d1/scans/x"}, {"POST", "/advisories/A1"}, {"GET", "/_test/reset"},
		{"POST", "/_test/export"}, {"GET", "/_test"}, {"OPTIONS", "/releases"},
		{"GET", "/acceptances"}, {"DELETE", "/acceptances"}, {"POST", "/acceptances/A1"},
		{"GET", "/advisories/A1/amendments"}, {"DELETE", "/advisories/A1/withdrawal"},
		{"POST", "/deployments/d1/withdrawal"},
	} {
		core := &recorder{}
		w := send(core, c[0], c[1], "")
		if w.Code != 404 || core.call != "" {
			t.Errorf("%s %s: %d, called %q", c[0], c[1], w.Code, core.call)
		} else if c[0] != "HEAD" {
			refused(t, w, 404, "not_found")
		}
	}
}

func TestStateTransfer(t *testing.T) {
	fleet := `{"teams":[],"deployments":[],"feed_token":"f","scanner_token":"s","ops_token":"o"}`
	core := &recorder{}
	if w := send(core, "POST", "/_test/reset", fleet); w.Code != 204 || w.Body.Len() != 0 || core.fleet.OpsToken != "o" {
		t.Errorf("reset: %d %s", w.Code, w.Body)
	}
	core = &recorder{}
	refused(t, send(core, "POST", "/_test/reset", `{}`), 422, "validation_failed")
	if core.call != "" {
		t.Error("an invalid reset must not reach the core")
	}
	w := send(core, "GET", "/_test/export", "")
	if body, _ := io.ReadAll(w.Body); w.Code != 200 || string(body) != `{"d":1}` ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("export: %d %s", w.Code, body)
	}
	if w := send(core, "POST", "/_test/import", `{"d":1}`); w.Code != 204 || core.doc != `{"d":1}` {
		t.Errorf("import: %d %q", w.Code, core.doc)
	}
	core.err = fmt.Errorf("%w: cut short", domain.ErrDocument)
	refused(t, send(core, "POST", "/_test/import", `{}`), 422, "validation_failed")
	core.err = errors.New("disk full")
	refused(t, send(core, "POST", "/_test/import", `{}`), 500, "internal_error")
	refused(t, send(core, "GET", "/_test/export", ""), 500, "internal_error")
	refused(t, send(core, "POST", "/_test/reset", fleet), 500, "internal_error")
}

func TestPanicIsAnsweredAndTheServerGoesOn(t *testing.T) {
	core := &recorder{panics: true}
	server := httptest.NewServer(New(core))
	defer server.Close()
	for _, panics := range []bool{true, false} {
		core.panics = panics
		res, err := http.Get(server.URL + "/summary")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := 200
		if panics {
			want = 500
		}
		if res.StatusCode != want {
			t.Errorf("panics=%v: %d", panics, res.StatusCode)
		}
	}
}

// "." and ".." are legal ids (spec §3). They must arrive as written: a router that cleans
// paths would redirect them away. Sent over a real connection, as the server sees them.
func TestDotIds(t *testing.T) {
	core := &recorder{}
	server := httptest.NewServer(New(core))
	defer server.Close()
	for _, c := range []struct{ method, path, call, id string }{
		{"GET", "/deployments/.", "deployment", "."},
		{"GET", "/deployments/..", "deployment", ".."},
		{"GET", "/advisories/%2E%2E", "advisory", ".."},
		{"POST", "/deployments/../scans", "execute", ".."},
		{"POST", "/advisories/./exploited", "execute", "."},
	} {
		*core = recorder{}
		req, err := http.NewRequest(c.method, server.URL+c.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultTransport.RoundTrip(req) // follows no redirect
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		got := core.id
		if c.method == "POST" {
			got = core.request.PathID
		}
		if res.StatusCode != 200 || core.call != c.call || got != c.id {
			t.Errorf("%s %s: %d, called %q with %q", c.method, c.path, res.StatusCode, core.call, got)
		}
	}
}
