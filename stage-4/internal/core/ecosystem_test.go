package core

import (
	"fmt"
	"reflect"
	"testing"

	"exposure/internal/wire"
)

// Stage 2, "Ecosystems": the same name in two ecosystems is two packages.
func TestAPackageIsItsEcosystemAndItsName(t *testing.T) {
	g := newRig(t)
	g.releaseIn("wren", "libz", 0, "1.0.0")
	g.want(g.post(scannerToken, "scans", "d1", scanBody(0, "plain libz 1.0.0")), 409, "unknown_release")
	g.want(g.post(feedToken, "yanks", "", versionBody("plain", "libz", "1.0.0", 0)), 409, "unknown_release")
	g.releaseIn("plain", "libz", 0, "1.0.0")
	g.releaseIn("crane", "libz", 0, "1.0.0")
	g.releaseIn("heron", "a", 0, "1.0.0")
	g.adviseIn("crane", "C", "libz", `{"introduced":null,"fixed":null}`, 50, 0)
	g.adviseIn("wren", "W", "libz", `{"introduced":null,"fixed":null}`, 50, 0)

	// In order of ecosystem name, then package name, whatever the scan's order.
	g.body(g.post(scannerToken, "scans", "d1", scanBody(1, "wren libz 1.0.0", "plain libz 1.0.0", "heron a 1.0.0", "crane libz 1.0.0")), 200,
		`{"deployment":{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0],"packages":[`+
			`{"ecosystem":"crane","package":"libz","version":"1.0.0"},{"ecosystem":"heron","package":"a","version":"1.0.0"},`+
			`{"ecosystem":"plain","package":"libz","version":"1.0.0"},{"ecosystem":"wren","package":"libz","version":"1.0.0"}],`+
			`"last_scan_day":1}}`)
	row := `{"deployment_id":"d1","advisory_id":%q,"ecosystem":%q,"package":"libz","version":"1.0.0","via":["libz"],"opened_day":1,"fix_by":91,"exploited":false,"overdue":false,"accepted_until":null}`
	crane, wren := fmt.Sprintf(row, "C", "crane"), fmt.Sprintf(row, "W", "wren")
	for query, want := range map[string]string{
		"":                        `{"exposures":[` + crane + `,` + wren + `],"has_more":false}`,
		"limit=1":                 `{"exposures":[` + crane + `],"has_more":true}`,
		"ecosystem=crane&limit=1": `{"exposures":[` + crane + `],"has_more":false}`,
		"ecosystem=wren&limit=1":  `{"exposures":[` + wren + `],"has_more":false}`,
		"ecosystem=wren&after=d1/W&deployment_id=d1": `{"exposures":[],"has_more":false}`,
		"ecosystem=plain": `{"exposures":[],"has_more":false}`,
	} {
		g.body(g.s.Exposures(opsToken, wire.ParseExposureQuery(query)), 200, want)
	}
	g.want(g.s.Exposures(opsToken, wire.ParseExposureQuery("ecosystem=robin")), 422, "validation_failed")
	g.want(g.s.Exposures(opsToken, wire.ParseExposureQuery("ecosystem=robin&deployment_id=none")), 404, "not_found")
}

// Stage 2, "Versions": rules go by the version, records keep the text.
func TestOneVersionInSeveralSpellings(t *testing.T) {
	g := newRig(t)
	g.releaseIn("heron", "libz", 0, "2.0", "3")
	for _, again := range []string{"2.0", "2", "2.0.0", "0!2.0"} {
		g.want(g.post(feedToken, "releases", "", versionBody("heron", "libz", again, 0)), 409, "already_released")
	}
	g.adviseIn("heron", "A1", "libz", `{"introduced":"2.0.0.0","fixed":"3.0"}`, 50, 1)
	g.scanAll("d1", 2, "heron libz 2")
	g.wantExposure("2", 2, 92)
	g.scanAll("d1", 5, "heron libz 2.0.0") // the same exposure, as the latest scan wrote it
	check := func() {
		t.Helper()
		g.wantExposure("2.0.0", 2, 92)
		d := decode[wire.DeploymentBody](g, g.s.Deployment(opsToken, "d1", nil, "")).Deployment
		if d.Packages[0].Version != "2.0.0" || *d.LastScanDay != 5 {
			t.Errorf("deployment %+v", d)
		}
		a := decode[wire.AdvisoryBody](g, g.s.Advisory(opsToken, "A1")).Advisory
		if *a.Ranges[0].Introduced != "2.0.0.0" || *a.Ranges[0].Fixed != "3.0" {
			t.Errorf("advisory %+v", a)
		}
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()
	// An upgrade names the release as it was released.
	want := []wire.UpgradeView{{DeploymentID: "d1", Ecosystem: "heron", Package: "libz", Version: "3"}}
	if got := g.planned(`{"day":7,"slots":1}`); !reflect.DeepEqual(got, want) {
		t.Errorf("plan %+v", got)
	}
	g.scanAll("d1", 8, "heron libz 3.0.0.0")
	g.wantNone()
}

// A release that comes between others moves none of the ranges over them.
func TestReleasesInAnyOrderAreInTheRightRanges(t *testing.T) {
	g := newRig(t)
	g.adviseIn("crane", "A1", "libz", `{"introduced":"1.2~rc1","fixed":"1.4-2"},{"introduced":"2.0","fixed":null}`, 50, 0)
	inside := map[string]bool{"1.4-2": false, "1.2~": false, "3": true, "1.2~rc1-0": true, "1.3": true, "1.4-1": true,
		"1.9": false, "2.0-0": true, "1": false, "1.2": true, "1.4-2a": false, "2.0~": false, "1.2~rc0": false}
	for _, v := range []string{"1.4-2", "1.2~", "3", "1.2~rc1-0", "1.3", "1.4-1", "1.9", "2.0-0", "1", "1.2", "1.4-2a", "2.0~", "1.2~rc0"} {
		g.releaseIn("crane", "libz", 0, v)
		for seen := range inside {
			r := g.post(scannerToken, "scans", "d1", scanBody(0, "crane libz "+seen))
			if r.Status == 200 && (len(g.exposures()) == 1) != inside[seen] {
				t.Errorf("after the release of %s: %s inside is %v", v, seen, !inside[seen])
			}
		}
	}
}

func TestYanks(t *testing.T) {
	g := newRig(t)
	g.releaseIn("heron", "libz", 0, "1.0", "2.0", "3.0")
	g.adviseIn("heron", "A1", "libz", `{"introduced":null,"fixed":"2"}`, 50, 0)
	g.want(g.post(feedToken, "yanks", "", versionBody("heron", "libz", "9", 0)), 409, "unknown_release")
	first := g.postKey(feedToken, "yanks", "", "y", versionBody("heron", "libz", "2.0.0", 4))
	g.body(first, 200, `{"yank":{"ecosystem":"heron","package":"libz","version":"2.0","day":4}}`)
	check := func() {
		t.Helper()
		g.body(g.postKey(feedToken, "yanks", "", "y", versionBody("heron", "libz", "2.0.0", 4)), 200, string(first.Body))
		g.want(g.post(feedToken, "yanks", "", versionBody("heron", "libz", "2", 4)), 409, "already_yanked")
		g.want(g.post(feedToken, "yanks", "", versionBody("heron", "libz", "2", 3)), 409, "stale_time")
		g.want(g.post(feedToken, "releases", "", versionBody("heron", "libz", "2", 4)), 409, "already_released")
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()
	g.scanAll("d3", 5, "heron libz 2.0") // may still run
	g.scanAll("d1", 5, "heron libz 1.0")
	got := g.planned(`{"day":7,"slots":5}`) // may also take d3 away from the yanked release
	if len(got) == 0 || got[0].DeploymentID != "d1" || got[0].Version != "3.0" {
		t.Errorf("plan %+v", got)
	}
	g.yank("heron", "libz", "3.0", 8)
	if got := g.planned(`{"day":14,"slots":5}`); len(got) != 0 {
		t.Errorf("a plan with yanked releases only: %+v", got)
	}
}

func TestFreezes(t *testing.T) {
	g := planRig(t, nil)
	freeze := func(deployment string, from, until, day int) string {
		return fmt.Sprintf(`{"deployment_id":%q,"from":%d,"until":%d,"day":%d}`, deployment, from, until, day)
	}
	first := g.postKey(team1, "freezes", "", "f", freeze("d3", 10, 12, 5))
	g.body(first, 201, `{"freeze":{"deployment_id":"d3","from":10,"until":12,"day":5}}`)
	others := g.postKey(team1, "freezes", "", "o", freeze("d2", 10, 12, 5))
	g.want(others, 404, "not_found")
	g.want(g.post(team1, "freezes", "", freeze("d2", 10, 12, 4)), 409, "stale_time")
	g.want(g.post(opsToken, "freezes", "", freeze("none", 10, 12, 5)), 404, "not_found")
	g.want(g.post(opsToken, "freezes", "", freeze("d3", 11, 14, 5)), 201, "") // overlaps
	g.want(g.post(team2, "freezes", "", freeze("d2", 5, 5, 5)), 201, "")      // keys are each team's own
	g.want(g.postKey(team2, "freezes", "", "f", freeze("d2", 6, 6, 5)), 201, "")

	// A team keeps its keys when it gets a new token.
	g.want(g.post(opsToken, "tokens", "", `{"team_id":"t1","token":"team-1b","day":5}`), 200, "")
	check := func() {
		t.Helper()
		g.body(g.postKey("team-1b", "freezes", "", "f", freeze("d3", 10, 12, 5)), 201, string(first.Body))
		g.body(g.postKey("team-1b", "freezes", "", "o", freeze("d2", 10, 12, 5)), 404, string(others.Body))
		g.want(g.postKey("team-1b", "freezes", "", "f", freeze("d3", 10, 13, 5)), 409, "idempotency_key_reuse")
	}
	check()
	g.restart()
	check()
	g.reimport()
	check()

	for day := 9; day <= 15; day++ { // only d3 has a window on every day
		want := map[bool]int{true: 0, false: 1}[day >= 10 && day <= 14]
		if day == 10 || day == 14 { // d2, and on day 14 also d1
			want = map[int]int{10: 1, 14: 2}[day]
		}
		got := g.planned(fmt.Sprintf(`{"day":%d,"slots":9}`, day))
		if len(got) != want {
			t.Errorf("day %d: %+v, want %d upgrades", day, got, want)
		}
	}
}
