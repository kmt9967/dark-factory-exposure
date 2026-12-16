package core

import (
	"encoding/json"
	"fmt"
	"testing"

	"exposure/internal/wire"
)

// rig drives a Service the way the server does: JSON bodies through wire, then the core.
type rig struct {
	t    testing.TB
	dir  string
	s    *Service
	keys int
}

const (
	feedToken, scannerToken, opsToken = "feed-token", "scanner-token", "ops-token"
	team1, team2                      = "team-1", "team-2"
)

// smallFleet has d1 (criticality 3, day 0 of the week) and d3 (1, every day) of t1, and d2
// (5, days 0 and 3) of t2.
const smallFleet = `{"teams":[{"team_id":"t1","token":"team-1"},{"team_id":"t2","token":"team-2"}],
 "deployments":[
  {"deployment_id":"d2","team_id":"t2","criticality":5,"windows":[3,0]},
  {"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0]},
  {"deployment_id":"d3","team_id":"t1","criticality":1,"windows":[0,1,2,3,4,5,6]}],
 "feed_token":"feed-token","scanner_token":"scanner-token","ops_token":"ops-token"}`

func newRig(t testing.TB) *rig {
	t.Helper()
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	g.reset(smallFleet)
	t.Cleanup(func() { g.s.Close() })
	return g
}

func (g *rig) open() {
	g.t.Helper()
	s, err := Open(g.dir)
	if err != nil {
		g.t.Fatal(err)
	}
	g.s = s
}

// restart drops the running service without closing it, as a killed process would, and starts
// another one on the same files.
func (g *rig) restart() {
	g.t.Helper()
	old := g.s
	g.open()
	old.Close()
}

func (g *rig) reset(body string) {
	g.t.Helper()
	fleet, err := wire.DecodeFleet([]byte(body))
	if err == nil {
		err = g.s.Reset(fleet)
	}
	if err != nil {
		g.t.Fatal(err)
	}
}

var ops7 = map[string]wire.Op{
	"releases": wire.OpRelease, "advisories": wire.OpAdvisory, "exploited": wire.OpExploited,
	"scans": wire.OpScan, "changes": wire.OpChange, "tokens": wire.OpToken, "plans": wire.OpPlan,
}

// request builds the request of a call such as ("scans", "d1").
func request(token, what, id, key, body string) wire.Request {
	path := "/" + what
	switch what {
	case "exploited":
		path = "/advisories/" + id + "/exploited"
	case "scans", "changes":
		path = "/deployments/" + id + "/" + what
	}
	return wire.NewRequest(wire.Received{
		Op: ops7[what], Token: token, Path: path, PathID: id, Keys: []string{key},
		Body: []byte(body),
	})
}

// post sends a request with a fresh key.
func (g *rig) post(token, what, id, body string) wire.Response {
	g.keys++
	return g.postKey(token, what, id, fmt.Sprintf("fresh-%d", g.keys), body)
}

func (g *rig) postKey(token, what, id, key, body string) wire.Response {
	return g.s.Execute(request(token, what, id, key, body))
}

func (g *rig) want(r wire.Response, status int, code string) {
	g.t.Helper()
	var e struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(r.Body, &e); err != nil {
		g.t.Fatalf("not JSON: %s", r.Body)
	}
	if r.Status != status || e.Error.Code != code || (code != "" && e.Error.Message == "") {
		g.t.Fatalf("got %d %s, want %d %s", r.Status, r.Body, status, code)
	}
}

func (g *rig) body(r wire.Response, status int, body string) {
	g.t.Helper()
	if r.Status != status || string(r.Body) != body {
		g.t.Fatalf("got  %d %s\nwant %d %s", r.Status, r.Body, status, body)
	}
}

func (g *rig) release(pkg string, day int, versions ...string) {
	g.t.Helper()
	for _, v := range versions {
		g.want(g.post(feedToken, "releases", "",
			fmt.Sprintf(`{"package":%q,"version":%q,"day":%d}`, pkg, v, day)), 201, "")
	}
}

// advise publishes an advisory on libz for [1.0.0, 1.2.0).
func (g *rig) advise(id string, severity, day int) {
	g.t.Helper()
	g.adviseRange(id, "libz", `{"introduced":"1.0.0","fixed":"1.2.0"}`, severity, day)
}

func (g *rig) adviseRange(id, pkg, ranges string, severity, day int) {
	g.t.Helper()
	g.want(g.post(feedToken, "advisories", "", fmt.Sprintf(
		`{"advisory_id":%q,"package":%q,"ranges":[%s],"severity":%d,"likelihood":7,"day":%d}`,
		id, pkg, ranges, severity, day)), 201, "")
}

func (g *rig) flag(id string, day int) {
	g.t.Helper()
	g.want(g.post(feedToken, "exploited", id, fmt.Sprintf(`{"day":%d}`, day)), 200, "")
}

// scan reports that a deployment runs libz at a version, or nothing for "".
func (g *rig) scan(deployment, libz string, day int) {
	g.t.Helper()
	packages := ""
	if libz != "" {
		packages = fmt.Sprintf(`{"package":"libz","version":%q}`, libz)
	}
	g.want(g.post(scannerToken, "scans", deployment,
		fmt.Sprintf(`{"day":%d,"packages":[%s]}`, day, packages)), 200, "")
}

// exposures lists every open exposure, as ops.
func (g *rig) exposures() []wire.ExposureView {
	g.t.Helper()
	body := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500}))
	if body.HasMore {
		g.t.Fatal("more than a page of exposures")
	}
	return body.Exposures
}

func decode[T any](g *rig, r wire.Response) T {
	g.t.Helper()
	var v T
	if r.Status != 200 && r.Status != 201 {
		g.t.Fatalf("got %d %s", r.Status, r.Body)
	}
	if err := json.Unmarshal(r.Body, &v); err != nil {
		g.t.Fatal(err)
	}
	return v
}
