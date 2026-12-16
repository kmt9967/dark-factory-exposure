package api_test

// Ecosystems, yanks and freezes, with the real core behind the routes.

import (
	"strings"
	"testing"
)

// heron is a fleet in which d1 and d2 run a heron libz that H1 covers, in two spellings of
// its version, beside a plain libz of the same name.
func heron(t *testing.T) *service {
	s := fresh(t)
	s.post(201, "", "/releases", "feed", `{"ecosystem":"heron","package":"libz","version":"1.9","day":0}`)
	s.post(201, "", "/releases", "feed", `{"ecosystem":"heron","package":"libz","version":"2.0","day":0}`)
	s.post(201, "", "/releases", "feed", release("1.9.0", 0))
	s.post(201, "", "/advisories", "feed",
		`{"advisory_id":"H1","ecosystem":"heron","package":"libz","ranges":[{"introduced":null,"fixed":"2"}],"severity":10,"likelihood":1,"day":0}`)
	s.post(200, "", "/deployments/d1/scans", "scan",
		`{"day":0,"packages":[{"ecosystem":"heron","package":"libz","version":"1.9.0"},{"package":"libz","version":"1.9.0"}]}`)
	s.post(200, "", "/deployments/d2/scans", "scan", `{"day":0,"packages":[{"ecosystem":"heron","package":"libz","version":"1.9"}]}`)
	return s
}

func TestEcosystemsAreSeparate(t *testing.T) {
	s := heron(t)
	// Ordered by ecosystem name, and each version as the scan wrote it.
	same(t, s.get(200, "", "/deployments/d1", "team1"),
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[{"ecosystem":"heron","package":"libz","version":"1.9.0"},{"ecosystem":"plain","package":"libz","version":"1.9.0"}],"last_scan_day":0}}`)
	same(t, s.get(200, "", "/exposures?ecosystem=plain", "ops"), `{"exposures":[],"has_more":false}`)
	if a := s.get(200, "", "/exposures?ecosystem=heron", "ops"); !strings.Contains(a, `"d1"`) || !strings.Contains(a, `"d2"`) {
		t.Error(a)
	}
	for _, q := range []string{"ecosystem=", "ecosystem=Heron", "ecosystem=npm", "ecosystem=heron&ecosystem=heron"} {
		s.get(422, "validation_failed", "/exposures?"+q, "ops")
	}
	// The same version written another way is already released; plain does not read "1.9".
	s.post(409, "already_released", "/releases", "feed", `{"ecosystem":"heron","package":"libz","version":"2.0.0","day":0}`)
	s.post(422, "validation_failed", "/releases", "feed", release("1.9", 0))
	// One slot for one version of a package that is not plain, on both deployments.
	same(t, s.post(201, "", "/plans", "ops", `{"day":0,"slots":1}`),
		`{"plan":{"day":0,"slots":1,"upgrades":[{"deployment_id":"d1","ecosystem":"heron","package":"libz","version":"2.0"},{"deployment_id":"d2","ecosystem":"heron","package":"libz","version":"2.0"}]}}`)
}

func TestYank(t *testing.T) {
	s := heron(t)
	s.post(409, "unknown_release", "/yanks", "feed", `{"ecosystem":"heron","package":"libz","version":"3","day":1}`)
	s.post(409, "unknown_release", "/yanks", "feed", `{"ecosystem":"crane","package":"libz","version":"2.0","day":1}`)
	// The answer names the release as it was released.
	same(t, s.post(200, "", "/yanks", "feed", `{"ecosystem":"heron","package":"libz","version":"2.0.0","day":1}`),
		`{"yank":{"ecosystem":"heron","package":"libz","version":"2.0","day":1}}`)
	s.post(409, "already_yanked", "/yanks", "feed", `{"ecosystem":"heron","package":"libz","version":"2","day":1}`)
	same(t, s.post(201, "", "/plans", "ops", `{"day":1,"slots":5}`), `{"plan":{"day":1,"slots":5,"upgrades":[]}}`)
	// A scan may still report it.
	s.post(200, "", "/deployments/d2/scans", "scan", `{"day":1,"packages":[{"ecosystem":"heron","package":"libz","version":"2.0"}]}`)
}

func TestFreeze(t *testing.T) {
	s := heron(t)
	body := `{"deployment_id":"d1","from":3,"until":3,"day":1}`
	same(t, s.post(201, "", "/freezes", "team1", body), `{"freeze":`+body+`}`)
	s.post(404, "not_found", "/freezes", "team2", body)
	s.post(404, "not_found", "/freezes", "ops", `{"deployment_id":"d9","from":3,"until":3,"day":1}`)
	s.post(409, "stale_time", "/freezes", "ops", `{"deployment_id":"d1","from":0,"until":3,"day":0}`)
	s.post(422, "validation_failed", "/freezes", "ops", `{"deployment_id":"d1","from":1,"until":3,"day":2}`)
	s.post(422, "validation_failed", "/freezes", "ops", `{"deployment_id":"d1","from":3,"until":2,"day":1}`)
	// Both have a window on day 3; d1 is frozen.
	same(t, s.post(201, "", "/plans", "ops", `{"day":3,"slots":5}`),
		`{"plan":{"day":3,"slots":5,"upgrades":[{"deployment_id":"d2","ecosystem":"heron","package":"libz","version":"2.0"}]}}`)
}
