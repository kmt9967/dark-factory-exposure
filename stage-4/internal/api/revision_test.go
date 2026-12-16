package api_test

// The requests that take something back or set it aside, with the real core behind them.

import (
	"strings"
	"testing"
)

func (s *service) has(body string, parts ...string) {
	s.t.Helper()
	for _, part := range parts {
		if !strings.Contains(body, part) {
			s.t.Errorf("%s is not in %s", part, body)
		}
	}
}

func TestAmendingAndWithdrawing(t *testing.T) {
	s := exposed(t)
	s.post(403, "forbidden", "/advisories/A1/amendments", "ops", `{"day":1,"severity":95}`)
	s.post(404, "not_found", "/advisories/A9/amendments", "feed", `{"day":1,"severity":95}`)
	s.post(422, "validation_failed", "/advisories/A1/amendments", "feed", `{"day":1}`)
	s.post(422, "validation_failed", "/advisories/A1/amendments", "feed", `{"day":1,"ranges":null}`)
	// How a version is written is judged by the advisory's ecosystem.
	s.post(422, "validation_failed", "/advisories/A1/amendments", "feed",
		`{"day":1,"ranges":[{"introduced":"1","fixed":null}]}`)
	s.has(s.post(200, "", "/advisories/A1/amendments", "feed", `{"day":1,"severity":95}`),
		`"severity":95`, `"amended_day":1`, `"withdrawn_day":null`)
	s.has(s.get(200, "", "/exposures", "ops"), `"fix_by":7`)

	s.has(s.post(200, "", "/advisories/A1/withdrawal", "feed", `{"day":2}`), `"withdrawn_day":2`)
	same(t, s.get(200, "", "/exposures", "ops"), `{"exposures":[],"has_more":false}`)
	s.post(409, "withdrawn", "/advisories/A1/amendments", "feed", `{"day":2,"severity":1}`)
	s.post(409, "withdrawn", "/advisories/A1/withdrawal", "feed", `{"day":2}`)
	s.post(409, "withdrawn", "/advisories/A1/exploited", "feed", `{"day":2}`)
	// What held before stays as it was known then.
	s.has(s.get(200, "", "/summary?as_of=1", "ops"), `"open_exposures":2`)
	s.has(s.get(200, "", "/exposures?as_of=0&known=0", "ops"), `"fix_by":30`)
	s.get(422, "validation_failed", "/summary?known=1", "ops")
	s.get(422, "validation_failed", "/summary?as_of=1&known=0", "ops")
	s.get(422, "validation_failed", "/exposures?as_of=1&known=3", "ops")
}

func TestExploitedSince(t *testing.T) {
	s := exposed(t)
	s.post(422, "validation_failed", "/advisories/A1/exploited", "feed", `{"day":3,"since":4}`)
	s.post(422, "validation_failed", "/advisories/A1/exploited", "feed", `{"day":3,"since":null}`)
	s.has(s.post(200, "", "/advisories/A1/exploited", "feed", `{"day":3,"since":1}`), `"exploited_day":1`)
}

func TestAcceptingARisk(t *testing.T) {
	s := exposed(t)
	body := `{"deployment_id":"d1","advisory_id":"A1","until":4,"day":1}`
	s.post(403, "forbidden", "/acceptances", "feed", body)
	s.post(404, "not_found", "/acceptances", "team2", body)
	s.post(409, "not_exposed", "/acceptances", "ops", `{"deployment_id":"d1","advisory_id":"A9","until":4,"day":1}`)
	s.post(422, "validation_failed", "/acceptances", "ops", `{"deployment_id":"d1","advisory_id":"A1","until":0,"day":1}`)
	first := s.want(201, "", "POST", "/acceptances", "team1", "once", body)
	same(t, first, `{"acceptance":{"deployment_id":"d1","advisory_id":"A1","from":1,"until":4}}`)
	same(t, s.want(201, "", "POST", "/acceptances", "team1", "once", body), first)
	s.has(s.get(200, "", "/exposures?deployment_id=d1", "team1"), `"accepted_until":4`)
	// It stays open and counts; all the risk left is that of d2.
	same(t, s.get(200, "", "/summary", "ops"),
		`{"day":1,"open_exposures":2,"overdue":0,"exploited_open":0,"risk":375}`)
	same(t, s.post(201, "", "/plans", "ops", `{"day":3,"slots":0}`), `{"plan":{"day":3,"slots":0,"upgrades":[]}}`)
	s.has(s.get(200, "", "/exposures?deployment_id=d1&as_of=1", "team1"), `"accepted_until":4`)
}
