package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"exposure/internal/wire"
)

// What the accepted stage 1 of the service (revision a14140c) exported after a small quarter,
// and the answers it had given until then. The files are never written anew, so a change of the
// stored form that breaks the upgrade shows here.
type stage1Quarter struct {
	Calls []struct {
		Token, Path, Key string
		Body             json.RawMessage
		Status           int
		Answer           string
	}
	Reads map[string]string // by path, as ops
}

func upgradedRig(t *testing.T) (*rig, stage1Quarter) {
	t.Helper()
	doc, err := os.ReadFile("testdata/stage-1-export.json")
	if err != nil {
		t.Fatal(err)
	}
	answers, err := os.ReadFile("testdata/stage-1-answers.json")
	if err != nil {
		t.Fatal(err)
	}
	var q stage1Quarter
	if err := json.Unmarshal(answers, &q); err != nil {
		t.Fatal(err)
	}
	g := newRig(t)
	if err := g.s.Import(doc); err != nil {
		t.Fatal(err)
	}
	return g, q
}

// callOf finds what rig.postKey calls a path.
func callOf(path string) (what, id string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 3 {
		return parts[2], parts[1]
	}
	return parts[0], ""
}

func TestAnUpgradeFromStage1ContinuesTheQuarter(t *testing.T) {
	for name, pause := range map[string]func(*rig){
		"at once": func(*rig) {}, "after a restart": (*rig).restart, "after another export": (*rig).reimport,
	} {
		t.Run(name, func(t *testing.T) {
			g, q := upgradedRig(t)
			pause(g)

			// Records are as they were, with the ecosystem beside each package.
			withEcosystem := func(s string) string {
				return strings.ReplaceAll(s, `"package":`, `"ecosystem":"plain","package":`)
			}
			all := wire.ExposureQuery{Limit: 100}
			g.body(g.s.Summary(opsToken, nil, ""), 200, q.Reads["/summary"])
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
