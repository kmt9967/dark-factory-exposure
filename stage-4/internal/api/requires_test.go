package api_test

// Requirements, "via" and reads of an earlier day, through the routes.

import (
	"fmt"
	"testing"
)

// web is a fleet in which d1 runs api and worker, which both hold libz below 1.1.0.
func web(t *testing.T) *service {
	s := fresh(t)
	publish := func(name, version, requires string) string {
		return s.post(201, "", "/releases", "feed",
			fmt.Sprintf(`{"package":%q,"version":%q,"day":0,"requires":%s}`, name, version, requires))
	}
	for _, v := range []string{"1.0.0", "1.1.0", "2.0.0"} {
		publish("libz", v, `[]`)
	}
	held := `[{"package":"libz","range":{"introduced":null,"fixed":"1.1.0"}}]`
	same(t, publish("api", "1.0.0", held),
		`{"release":{"ecosystem":"plain","package":"api","version":"1.0.0","day":0,"requires":`+held+`}}`)
	publish("worker", "1.0.0", held)
	publish("api", "2.0.0", `[{"package":"libz","range":{"introduced":"1.1.0","fixed":null}}]`)
	publish("worker", "2.0.0", `[{"package":"libz","range":{"introduced":"1.1.0","fixed":"2.0.0"}}]`)
	s.post(201, "", "/advisories", "feed",
		`{"advisory_id":"Z1","package":"libz","ranges":[{"introduced":null,"fixed":"1.1.0"}],"severity":90,"likelihood":500,"day":0}`)
	s.post(200, "", "/deployments/d1/scans", "scan",
		`{"day":0,"packages":[{"package":"libz","version":"1.0.0"},{"package":"api","version":"1.0.0"},{"package":"worker","version":"1.0.0"}]}`)
	return s
}

func TestUpgradesThatOnlyWorkTogether(t *testing.T) {
	s := web(t)
	same(t, s.get(200, "", "/exposures", "team1"),
		`{"exposures":[{"deployment_id":"d1","advisory_id":"Z1","ecosystem":"plain","package":"libz","version":"1.0.0","via":["api","worker"],"opened_day":0,"fix_by":7,"exploited":false,"overdue":false,"accepted_until":null}],"has_more":false}`)
	same(t, s.post(201, "", "/plans", "ops", `{"day":0,"slots":2}`),
		`{"plan":{"day":0,"slots":2,"upgrades":[]}}`)
	same(t, s.post(201, "", "/plans", "ops", `{"day":7,"slots":3}`),
		`{"plan":{"day":7,"slots":3,"upgrades":[`+
			`{"deployment_id":"d1","ecosystem":"plain","package":"api","version":"2.0.0"},`+
			`{"deployment_id":"d1","ecosystem":"plain","package":"libz","version":"1.1.0"},`+
			`{"deployment_id":"d1","ecosystem":"plain","package":"worker","version":"2.0.0"}]}}`)
}

func TestRequirementsThatAreRefused(t *testing.T) {
	s := fresh(t)
	entry := `{"package":"other","range":{"introduced":null,"fixed":null}}`
	for _, requires := range []string{
		`null`, `{}`, `[` + entry + `,` + entry + `]`,
		`[{"package":"app","range":{"introduced":null,"fixed":null}}]`,
		`[{"package":"other"}]`, `[{"package":"other","range":{"introduced":null}}]`,
		`[{"package":"other","range":{"introduced":null,"fixed":null},"note":1}]`,
	} {
		s.post(422, "validation_failed", "/releases", "feed",
			`{"package":"app","version":"1.0.0","day":0,"requires":`+requires+`}`)
	}
}

func TestReadsOfAnEarlierDay(t *testing.T) {
	s := exposed(t)
	s.post(200, "", "/advisories/A1/exploited", "feed", `{"day":3}`)
	same(t, s.get(200, "", "/summary", "ops"),
		`{"day":3,"open_exposures":2,"overdue":0,"exploited_open":2,"risk":6000}`)
	same(t, s.get(200, "", "/summary?as_of=2", "ops"),
		`{"day":2,"open_exposures":2,"overdue":0,"exploited_open":0,"risk":600}`)
	same(t, s.get(200, "", "/exposures?as_of=0&limit=1", "team1"),
		`{"exposures":[{"deployment_id":"d1","advisory_id":"A1","ecosystem":"plain","package":"libz","version":"1.0.0","via":["libz"],"opened_day":0,"fix_by":30,"exploited":false,"overdue":false,"accepted_until":null}],"has_more":false}`)
	same(t, s.get(200, "", "/deployments/d1?as_of=0", "team1"),
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[{"ecosystem":"plain","package":"libz","version":"1.0.0"}],"last_scan_day":0}}`)
	for _, path := range []string{"/summary", "/exposures", "/deployments/d1"} {
		for _, asOf := range []string{"4", "-1", "x", "", "1&as_of=2"} {
			s.get(422, "validation_failed", path+"?as_of="+asOf, "ops")
		}
		s.get(401, "unauthenticated", path+"?as_of=x", "nobody")
	}
}
