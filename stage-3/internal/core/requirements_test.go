package core

import (
	"fmt"
	"testing"

	"exposure/internal/rules"
	"exposure/internal/wire"
)

// releaseRequiring publishes a version of a wren package; requires is as in the body.
func (g *rig) releaseRequiring(pkg, version string, day int, requires string) wire.Response {
	return g.post(feedToken, "releases", "", fmt.Sprintf(
		`{"ecosystem":"wren","package":%q,"version":%q,"day":%d,"requires":[%s]}`, pkg, version, day, requires))
}

func libzIn(introduced, fixed string) string {
	return fmt.Sprintf(`{"package":"libz","range":{"introduced":%q,"fixed":%q}}`, introduced, fixed)
}

func TestARecordShowsWhatTheReleaseRequires(t *testing.T) {
	g := newRig(t)
	g.body(g.releaseRequiring("app", "2.1.0", 3, `{"package":"libz","range":{"introduced":"1.2.0+x","fixed":null}}`), 201,
		`{"release":{"ecosystem":"wren","package":"app","version":"2.1.0","day":3,`+
			`"requires":[{"package":"libz","range":{"introduced":"1.2.0+x","fixed":null}}]}}`)
	g.body(g.releaseRequiring("app", "2.2.0", 3, ""), 201,
		`{"release":{"ecosystem":"wren","package":"app","version":"2.2.0","day":3,"requires":[]}}`)
}

// The example of "Plans": only all three upgrades together close the exposure.
func TestUpgradesThatOnlyWorkTogether(t *testing.T) {
	g := newRig(t)
	for _, client := range []string{"api", "worker"} {
		g.want(g.releaseRequiring(client, "1.0.0", 0, `{"package":"libz","range":{"introduced":null,"fixed":"1.1.0"}}`), 201, "")
	}
	g.want(g.releaseRequiring("api", "2.0.0", 0, `{"package":"libz","range":{"introduced":"1.1.0","fixed":null}}`), 201, "")
	g.want(g.releaseRequiring("worker", "2.0.0", 0, libzIn("1.1.0", "2.0.0")), 201, "")
	g.releaseIn("wren", "libz", 0, "2.0.0", "1.0.0", "1.1.0") // only now: the requirements came first
	g.adviseIn("wren", "A1", "libz", `{"introduced":null,"fixed":"1.1.0"}`, 50, 0)
	g.scanAll("d3", 0, "wren api 1.0.0", "wren libz 1.0.0", "wren worker 1.0.0")
	if e := g.exposures(); fmt.Sprint(e[0].Via) != "[api worker]" {
		t.Errorf("via %v", e[0].Via)
	}
	for day, c := range []struct {
		slots int
		want  map[string]string
	}{
		{2, map[string]string{}},
		{3, map[string]string{"api": "2.0.0", "worker": "2.0.0", "libz": "1.1.0"}},
	} {
		got := map[string]string{}
		for _, u := range decode[wire.PlanBody](g, g.post(opsToken, "plans", "", fmt.Sprintf(`{"day":%d,"slots":%d}`, day, c.slots))).Plan.Upgrades {
			got[u.Package] = u.Version
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%d slots: %v, want %v", c.slots, got, c.want)
		}
	}
}

// Packages that require each other are not top-level, and what only they reach has an empty via.
func TestPackagesInACircleAreNotTopLevel(t *testing.T) {
	g := newRig(t)
	needs := func(p string) string {
		return fmt.Sprintf(`{"package":%q,"range":{"introduced":null,"fixed":null}}`, p)
	}
	for _, r := range [][2]string{{"a", needs("b")}, {"b", needs("a") + "," + needs("libz")}, {"c", needs("absent")}, {"libz", ""}} {
		g.want(g.releaseRequiring(r[0], "1.0.0", 0, r[1]), 201, "")
	}
	g.want(g.releaseRequiring("c", "2.0.0", 0, needs("a")), 201, "")
	g.adviseIn("wren", "A1", "libz", `{"introduced":null,"fixed":"9.0.0"}`, 50, 0)
	for day, c := range []struct{ runs, want string }{{"wren c 1.0.0", "[]"}, {"wren c 2.0.0", "[c]"}} {
		g.scanAll("d1", day, "wren a 1.0.0", "wren b 1.0.0", "wren libz 1.0.0", c.runs)
		if got := g.exposures(); fmt.Sprint(got[0].Via) != c.want {
			t.Errorf("with %s: via %v, want %s", c.runs, got[0].Via, c.want)
		}
	}
}

// The planner sees a range as the releases in it, which shift as others arrive, and learns
// whether later ones may fall outside.
func TestPlannerSeesWhichReleasesMeetARequirement(t *testing.T) {
	g := newRig(t)
	g.want(g.releaseRequiring("app", "1.0.0", 0, libzIn("1.1.0", "2.0.0")), 201, "")
	g.want(g.releaseRequiring("app", "2.0.0", 0, `{"package":"libz","range":{"introduced":"1.1.0","fixed":null}}`), 201, "")
	for _, c := range []struct {
		pkg, version string // released before the planner is asked
		libz         int    // its index then
		capped, open [2]int // From and To
	}{
		{"app", "3.0.0", 1, [2]int{0, 0}, [2]int{0, 0}},
		{"libz", "1.1.0", 1, [2]int{0, 1}, [2]int{0, 1}},
		{"libz", "1.0.0", 1, [2]int{1, 2}, [2]int{1, 2}},
		{"libz", "2.0.0", 1, [2]int{1, 2}, [2]int{1, 3}},
		{"aaa", "1.0.0", 2, [2]int{1, 2}, [2]int{1, 3}},
		{"libz", "1.5.0", 2, [2]int{1, 3}, [2]int{1, 4}},
	} {
		g.want(g.releaseRequiring(c.pkg, c.version, 0, ""), 201, "")
		app := g.s.state.plannerInput(0, 1).Packages[c.libz-1]
		for i, want := range []rules.Requirement{
			{Package: c.libz, From: c.capped[0], To: c.capped[1], Capped: true},
			{Package: c.libz, From: c.open[0], To: c.open[1]},
		} {
			if got := app.Releases[i].Requires; len(got) != 1 || got[0] != want {
				t.Errorf("after %s %s: %+v, want %+v", c.pkg, c.version, got, want)
			}
		}
	}
}
