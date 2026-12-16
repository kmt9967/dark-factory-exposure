package core

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"exposure/internal/core/journal"
	"exposure/internal/version"
	"exposure/internal/wire"
)

// quarter is what an accepted stage of the service (revisions a14140c, 6ffe84a and f98526d)
// answered in a small quarter, after which it exported a document. In the one called
// stage-3-after-2, stage 3 first took over the document of stage 2. The files in testdata are never written
// anew, so a change of the stored form that breaks an upgrade shows here.
type quarter struct {
	Calls []struct {
		Token, Path, Key string
		Body             json.RawMessage
		Status           int
		Answer           string
	}
	Reads map[string]string // by path, as ops
}

// readQuarter returns the document that a stage exported, and the quarter that led to it.
func readQuarter(t *testing.T, name string) (doc []byte, q quarter) {
	t.Helper()
	doc, err := os.ReadFile("testdata/" + name + "-export.json")
	if err != nil {
		t.Fatal(err)
	}
	answers, err := os.ReadFile("testdata/" + name + "-answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(answers, &q); err != nil {
		t.Fatal(err)
	}
	return doc, q
}

// takenOver are the ways a service comes to what an earlier stage stored.
var takenOver = map[string]func(g *rig, doc []byte){
	"at once":              (*rig).importDocument,
	"after a restart":      func(g *rig, doc []byte) { g.importDocument(doc); g.restart() },
	"after another export": func(g *rig, doc []byte) { g.importDocument(doc); g.reimport() },
	"from its data folder": func(g *rig, doc []byte) {
		blocks, err := journal.DecodeDocument(doc)
		if err != nil {
			g.t.Fatal(err)
		}
		g.s.Close()
		old, err := journal.Create(g.dir, blocks)
		if err != nil {
			g.t.Fatal(err)
		}
		old.Close()
		g.open()
		g.restart()
	},
}

func (g *rig) importDocument(doc []byte) {
	g.t.Helper()
	if err := g.s.Import(doc); err != nil {
		g.t.Fatal(err)
	}
}

// callOf finds what rig.postKey calls a path.
func callOf(path string) (what, id string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 3 {
		return parts[2], parts[1]
	}
	return parts[0], ""
}

// laterFields are what records have now and did not have in an earlier stage.
var laterFields = []struct {
	after *regexp.Regexp
	with  string
}{
	// Nothing required anything before stage 3, so a package came from itself.
	{regexp.MustCompile(`("package":)("[^"]*")(,"version":"[^"]*",)("opened_day")`), `$1$2$3"via":[$2],$4`},
	{regexp.MustCompile(`("overdue":(true|false))`), `$1,"accepted_until":null`},
	{regexp.MustCompile(`("exploited_day":(null|[0-9]+))`), `$1,"amended_day":null,"withdrawn_day":null`},
}

// asShownNow adds to records of an earlier stage the fields they have now.
func asShownNow(s string) string {
	for _, f := range laterFields {
		s = f.after.ReplaceAllString(s, f.with)
	}
	return s
}

func TestAnUpgradeFromStage1ContinuesTheQuarter(t *testing.T) {
	for name, takeOver := range takenOver {
		t.Run(name, func(t *testing.T) {
			doc, q := readQuarter(t, "stage-1")
			g := newRig(t)
			takeOver(g, doc)

			// Records are as they were, with the ecosystem beside each package.
			withEcosystem := func(s string) string {
				return asShownNow(strings.ReplaceAll(s, `"package":`, `"ecosystem":"plain","package":`))
			}
			all := wire.ExposureQuery{Limit: 100}
			g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, q.Reads["/summary"])
			g.body(g.s.Exposures(opsToken, all), 200, withEcosystem(q.Reads["/exposures"]))
			g.body(g.s.Advisory(opsToken, "A1"), 200, withEcosystem(q.Reads["/advisories/A1"]))
			for _, d := range []string{"d1", "d2", "d3"} {
				g.body(g.s.Deployment(opsToken, d, nil, ""), 200, withEcosystem(q.Reads["/deployments/"+d]))
			}

			// Answers are repeated byte for byte, so without an ecosystem. The feed and t1 have
			// had new tokens since.
			now := map[string]string{"feed-token": "feed-2", "team-1": "team-1b"}
			for _, c := range q.Calls {
				token := c.Token
				if token == "feed-token" {
					token = now[token]
				}
				what, id := callOf(c.Path)
				g.body(g.postKey(token, what, id, c.Key, string(c.Body)), c.Status, c.Answer)
			}
			for old := range now {
				g.want(g.post(opsToken, "tokens", "", `{"role":"scanner","token":"`+old+`","day":11}`), 409, "token_taken")
				g.want(g.s.Exposures(old, all), 401, "unauthenticated")
			}

			// The quarter goes on: releases, plans, the highest day and what plans are made from.
			g.want(g.post("feed-2", "releases", "", `{"package":"libz","version":"1.0.0","day":11}`), 409, "already_released")
			g.want(g.post("feed-2", "releases", "", `{"ecosystem":"wren","package":"libz","version":"1.0.0","day":11}`), 201, "")
			g.want(g.post("feed-2", "releases", "", `{"package":"libz","version":"9.0.0","day":10}`), 409, "stale_time")
			g.want(g.post(opsToken, "plans", "", `{"day":11,"slots":1}`), 409, "already_planned")
			g.want(g.post("feed-2", "yanks", "", `{"package":"libz","version":"1.2.0","day":11}`), 200, "")
			g.want(g.post("team-1b", "freezes", "", `{"deployment_id":"d1","from":11,"until":20,"day":11}`), 201, "")
			in := g.s.state.plannerInput(12, 1)
			if in.PastSlots != [7]int64{4: 7} || in.PastPlans != [7]int{4: 2} {
				t.Errorf("past slots %v in plans %v", in.PastSlots, in.PastPlans)
			}
			g.scanAll("d1", 12, "plain apt-x 0.10.0", "plain libz 1.0.0", "wren libz 1.0.0+x")
			if got := g.exposures(); len(got) != 4 || got[0].AdvisoryID != "A1" || got[0].OpenedDay != 2 {
				t.Errorf("after a scan: %+v", got)
			}
		})
	}
}

func TestAnUpgradeFromStage2ContinuesTheQuarter(t *testing.T) {
	for name, takeOver := range takenOver {
		t.Run(name, func(t *testing.T) {
			doc, q := readQuarter(t, "stage-2")
			g := newRig(t)
			takeOver(g, doc)

			all := wire.ExposureQuery{Limit: 100}
			g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, q.Reads["/summary"])
			g.body(g.s.Exposures(opsToken, all), 200, asShownNow(q.Reads["/exposures"]))
			g.body(g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 100, Ecosystem: version.Heron}), 200,
				asShownNow(q.Reads["/exposures?ecosystem=heron"]))
			for _, a := range []string{"A1", "A2", "A3", "A4"} {
				g.body(g.s.Advisory(opsToken, a), 200, asShownNow(q.Reads["/advisories/"+a]))
			}
			for _, d := range []string{"d1", "d2", "d3"} {
				g.body(g.s.Deployment(opsToken, d, nil, ""), 200, q.Reads["/deployments/"+d])
			}

			// Answers are repeated byte for byte, so without requires.
			for _, c := range q.Calls {
				token := c.Token
				if token == "feed-token" {
					token = "feed-2"
				}
				what, id := callOf(c.Path)
				g.body(g.postKey(token, what, id, c.Key, string(c.Body)), c.Status, c.Answer)
			}

			// The quarter goes on. A package that required nothing is now brought in by another.
			post := func(what, body string, status int, code string) {
				t.Helper()
				g.want(g.post("feed-2", what, "", body), status, code)
			}
			post("releases", `{"ecosystem":"crane","package":"zed","version":"1.2-1","day":11}`, 409, "already_released")
			post("releases", `{"ecosystem":"wren","package":"libz","version":"9.0.0","day":9}`, 409, "stale_time")
			post("yanks", `{"ecosystem":"wren","package":"libz","version":"1.1.0","day":11}`, 409, "already_yanked")
			g.want(g.post(opsToken, "plans", "", `{"day":10,"slots":1}`), 409, "already_planned")
			post("releases", `{"ecosystem":"wren","package":"app","version":"1.0.0","day":11,`+
				`"requires":[{"package":"libz","range":{"introduced":"1.2.0","fixed":null}}]}`, 201, "")
			g.scanAll("d3", 11, "wren app 1.0.0", "wren libz 1.0.0-rc.1")
			got := g.exposures()
			if last := got[len(got)-1]; last.AdvisoryID != "A2" || last.OpenedDay != 3 || fmt.Sprint(last.Via) != "[app]" {
				t.Errorf("after a scan: %+v", last)
			}
			// libz must satisfy app, and the only release that closes A2 and does is 1.2.0.
			plan := decode[wire.PlanBody](g, g.post(opsToken, "plans", "", `{"day":12,"slots":1}`)).Plan
			if want := (wire.UpgradeView{DeploymentID: "d3", Ecosystem: version.Wren, Package: "libz", Version: "1.2.0"}); len(plan.Upgrades) != 1 || plan.Upgrades[0] != want {
				t.Errorf("planned %+v", plan.Upgrades)
			}
		})
	}
}

// After an import from an earlier stage, as_of is at least the highest day of the document, also
// when that stage's data folder is opened, and whatever happens to the state from then on.
func TestThePastBeginsWhereAnEarlierStageEnded(t *testing.T) {
	for stage, highest := range map[string]int64{"stage-1": 11, "stage-2": 10} {
		for name, takeOver := range takenOver {
			t.Run(stage+" "+name, func(t *testing.T) {
				doc, q := readQuarter(t, stage)
				g := newRig(t)
				takeOver(g, doc)
				check := func() {
					t.Helper()
					for _, asOf := range []int64{0, highest - 1, highest, highest + 1} {
						status, code := 422, "validation_failed"
						if asOf >= highest && asOf <= g.s.state.day {
							status, code = 200, ""
						}
						g.want(g.s.Summary(opsToken, wire.Moment{AsOf: &asOf}, ""), status, code)
						g.want(g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 1, Moment: wire.Moment{AsOf: &asOf}}), status, code)
						g.want(g.s.Deployment(opsToken, "d1", &asOf, ""), status, code)
					}
					g.body(g.s.Summary(opsToken, wire.Moment{AsOf: &highest}, ""), 200, q.Reads["/summary"])
				}
				check()
				g.want(g.post(opsToken, "changes", "d1", fmt.Sprintf(`{"day":%d,"criticality":5}`, highest+1)), 200, "")
				check()
				g.restart()
				check()
				g.reimport()
				check()
				g.reset(smallFleet) // and all is known again
				today := int64(0)
				g.want(g.s.Summary(opsToken, wire.Moment{AsOf: &today}, ""), 200, "")
			})
		}
	}
}

// read asks for a path as ops.
func (g *rig) read(path string) wire.Response {
	g.t.Helper()
	u, err := url.Parse(path)
	if err != nil {
		g.t.Fatal(err)
	}
	at := wire.Moment{}
	for name, day := range map[string]**int64{"as_of": &at.AsOf, "known": &at.Known} {
		if text := u.Query().Get(name); text != "" {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				g.t.Fatal(err)
			}
			*day = &n
		}
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch parts[0] {
	case "summary":
		return g.s.Summary(opsToken, at, "")
	case "exposures":
		return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 100, Ecosystem: version.Ecosystem(u.Query().Get("ecosystem")), Moment: at})
	case "deployments":
		return g.s.Deployment(opsToken, parts[1], at.AsOf, "")
	default:
		return g.s.Advisory(opsToken, parts[1])
	}
}

func TestAnUpgradeFromStage3ContinuesTheQuarter(t *testing.T) {
	for _, c := range []struct {
		name           string
		first, highest int64 // the days that stage 3 could be asked about
		feed           string
	}{{"stage-3", 0, 21, feedToken}, {"stage-3-after-2", 10, 32, "feed-2"}} {
		for how, takeOver := range takenOver {
			t.Run(c.name+" "+how, func(t *testing.T) {
				doc, q := readQuarter(t, c.name)
				g := newRig(t)
				takeOver(g, doc)
				invalid := func(path string, args ...any) {
					t.Helper()
					g.want(g.read(fmt.Sprintf(path, args...)), 422, "validation_failed")
				}
				// What was read before, of every day, reads the same, also as known on the last
				// day of stage 3. What was known before that cannot be told.
				before := func() {
					t.Helper()
					for path, answer := range q.Reads {
						if !strings.Contains(path, "as_of") && g.s.state.day > c.highest {
							continue
						}
						g.body(g.read(path), 200, asShownNow(answer))
						if strings.Contains(path, "as_of") && !strings.HasPrefix(path, "/deployments") {
							g.body(g.read(fmt.Sprint(path, "&known=", c.highest)), 200, asShownNow(answer))
							invalid("%s&known=%d", path, c.highest-1)
						}
					}
					invalid("/summary?as_of=%d", c.first-1)
					for _, c := range q.Calls {
						what, id := callOf(c.Path)
						token := strings.Replace(c.Token, "team-2", "team-2b", 1)
						g.body(g.postKey(token, what, id, c.Key, string(c.Body)), c.Status, c.Answer)
					}
				}
				before()

				if in := g.s.state.plannerInput(c.highest+1, 1); len(in.Recent) != 2 || len(in.Recent[1].Upgrades) == 0 && len(in.Recent[0].Upgrades) == 0 {
					t.Errorf("the planner is told of the plans %+v", in.Recent)
				}

				// The quarter goes on. Scans come late, but none from before the upgrade.
				post := func(token, what, id, body string, day int64, status int, code string) {
					t.Helper()
					g.want(g.post(token, what, id, fmt.Sprintf(body, day)), status, code)
				}
				empty := `{"day":%d,"packages":[]}`
				post(scannerToken, "scans", "d3", empty, c.highest-1, 409, "stale_time")
				post(opsToken, "changes", "d1", `{"day":%d,"criticality":5}`, c.highest+10, 200, "")
				post(scannerToken, "scans", "d3", empty, c.highest-1, 409, "stale_time")
				before()
				post(scannerToken, "scans", "d2", empty, c.highest+1, 200, "") // late
				post(c.feed, "amendments", "Q1", `{"day":%d,"severity":95}`, c.highest+10, 200, "")
				post(c.feed, "withdrawal", "Q2", `{"day":%d}`, c.highest+10, 200, "")
				post(team1, "acceptances", "", `{"deployment_id":"d1","advisory_id":"Q5","until":90,"day":%d}`, c.highest+10, 201, "")
				before()
				for _, again := range []func(){g.restart, g.reimport} {
					again()
					before()
					post(scannerToken, "scans", "d3", empty, c.highest-1, 409, "stale_time")
				}
			})
		}
	}
}
