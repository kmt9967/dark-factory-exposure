package wire

import (
	"strings"
	"testing"

	"exposure/internal/version"
)

func request(path, key, body string) Request {
	return NewRequest(Received{Op: OpPlan, Token: "o", Path: path, Keys: []string{key}, Body: []byte(body)})
}

func TestFingerprint(t *testing.T) {
	base := request("/plans", "k", `{"day":7,"slots":12}`).Fingerprint
	same := request("/plans", "other", " { \"slots\" : 12 ,\n\"d\\u0061y\": 7 } ").Fingerprint
	if same != base {
		t.Error("equal values must agree whatever the spacing, key order and escapes")
	}
	for name, other := range map[string]Request{
		"value":   request("/plans", "k", `{"day":7,"slots":13}`),
		"type":    request("/plans", "k", `{"day":7,"slots":"12"}`),
		"path":    request("/releases", "k", `{"day":7,"slots":12}`),
		"garbage": request("/plans", "k", `{"day":7,"slots":12}x`),
	} {
		if other.Fingerprint == base {
			t.Errorf("a different %s must give a different fingerprint", name)
		}
	}
	if request("/plans", "k", `[1,2]`).Fingerprint == request("/plans", "k", `[2,1]`).Fingerprint {
		t.Error("list order counts")
	}
}

func TestNewRequestProblems(t *testing.T) {
	good := `{"day":7,"slots":12}`
	if r := request("/plans", "k", good); r.Problem != "" || r.Key != "k" || r.Body != (Plan{Day: 7, Slots: 12}) {
		t.Errorf("good: %+v", r)
	}
	if r := request("/plans", "k", `{}`); r.Problem == "" || r.Key != "k" || r.Body != nil {
		t.Errorf("bad body keeps its key: %+v", r)
	}
	for _, key := range []string{strings.Repeat("é", 200), strings.Repeat("k", 200), "k"} {
		if r := request("/plans", key, good); r.Problem != "" {
			t.Errorf("key of %d bytes refused: %s", len(key), r.Problem)
		}
	}
	for _, keys := range [][]string{nil, {""}, {strings.Repeat("k", 201)}, {"a", "b"}, {"\xff"}} {
		r := NewRequest(Received{Op: OpPlan, Path: "/plans", Keys: keys, Body: []byte(good)})
		if r.Problem == "" || r.Key != "" || r.Body != nil {
			t.Errorf("keys %q: %+v", keys, r)
		}
	}
}

func TestViews(t *testing.T) {
	for want, got := range map[string]Response{
		`{"exposures":[],"has_more":false}`:                                     JSON(200, ExposuresBody{}),
		`{"plan":{"day":1,"slots":0,"upgrades":[]}}`:                            JSON(201, PlanBody{PlanView{Day: 1}}),
		`{"yank":{"ecosystem":"wren","package":"p","version":"1.0.0","day":2}}`: JSON(200, YankBody{YankView{Ecosystem: version.Wren, Package: "p", Version: "1.0.0", Day: 2}}),
		`{"freeze":{"deployment_id":"d1","from":1,"until":3,"day":0}}`:          JSON(201, FreezeBody{FreezeView{DeploymentID: "d1", From: 1, Until: 3}}),
		`{"token":{"role":"feed","day":0}}`:                                     JSON(200, TokenBody{TokenView{Role: "feed"}}),
		`{"token":{"team_id":"t1","day":12}}`:                                   JSON(200, TokenBody{TokenView{TeamID: "t1", Day: 12}}),
		`{"error":{"code":"not_found","message":"no <such> thing"}}`:            Error(404, CodeNotFound, "no <such> thing"),
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[],"last_scan_day":null}}`: JSON(200, DeploymentBody{DeploymentView{ID: "d1", TeamID: "t1", Criticality: 3, Windows: []int{0}}}),
	} {
		if string(got.Body) != want {
			t.Errorf("got %s\nwant %s", got.Body, want)
		}
	}
}
