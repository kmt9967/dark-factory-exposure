package core

import (
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"exposure/internal/version"
	"exposure/internal/wire"
)

// model is the specification read literally and without care for speed: after every request it
// works out from scratch which pairs are exposed. The service must agree with it. It trusts
// only the order of versions, which has its own tests.
type model struct {
	day         int64
	releases    map[pkgName][]*modelRelease
	advisories  map[string]wire.Advisory
	exploited   map[string]bool
	running     map[string]map[pkgName]version.V
	criticality map[string]int
	windows     map[string][]int
	frozen      map[string]map[int64]bool // deployment and day
	opened      map[[2]string]int64       // deployment and advisory
}

type modelRelease struct {
	version version.V
	yanked  bool
}

// released finds the release that is the same version, however it is written.
func (m *model) released(p pkgName, v version.V) *modelRelease {
	for _, r := range m.releases[p] {
		if r.version.Compare(v) == 0 {
			return r
		}
	}
	return nil
}

func inside(a wire.Advisory, v version.V) bool {
	return slices.ContainsFunc(a.Ranges, func(r version.Range) bool { return r.Contains(v) })
}

func (m *model) update(day int64) {
	m.day = day
	for d, runs := range m.running {
		for id, a := range m.advisories {
			pair := [2]string{d, id}
			v, affected := runs[pkgName{a.Ecosystem, a.Package}]
			_, was := m.opened[pair]
			switch holds := affected && inside(a, v); {
			case holds && !was:
				m.opened[pair] = day
			case !holds:
				delete(m.opened, pair)
			}
		}
	}
}

func (m *model) exposures(only version.Ecosystem) (rows []wire.ExposureView, sum wire.SummaryView) {
	sum.Day = m.day
	for pair, opened := range m.opened {
		a := m.advisories[pair[1]]
		due := int64(180)
		for severity, days := range map[int]int64{40: 90, 70: 30, 90: 7} {
			if a.Severity >= severity {
				due = min(due, days)
			}
		}
		row := wire.ExposureView{DeploymentID: pair[0], AdvisoryID: pair[1], Ecosystem: a.Ecosystem, Package: a.Package,
			Version:   m.running[pair[0]][pkgName{a.Ecosystem, a.Package}].String(),
			OpenedDay: opened, FixBy: opened + due,
			Exploited: m.exploited[pair[1]], Overdue: m.day > opened+due}
		if only == "" || a.Ecosystem == only {
			rows = append(rows, row)
		}
		w := int64(m.criticality[pair[0]] * a.Severity)
		sum.OpenExposures++
		if row.Exploited {
			sum.ExploitedOpen++
			w *= 10
		}
		if row.Overdue {
			sum.Overdue++
			w *= 5
		}
		sum.Risk += w
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].DeploymentID != rows[j].DeploymentID {
			return rows[i].DeploymentID < rows[j].DeploymentID
		}
		return rows[i].AdvisoryID < rows[j].AdvisoryID
	})
	return rows, sum
}

// brokenRule says how a plan breaks rule 3 or 4 of §1, or "".
func (m *model) brokenRule(day int64, slots int, plan []wire.UpgradeView) string {
	open := func(d string) bool {
		return slices.Contains(m.windows[d], int(day%7)) && !m.frozen[d][day]
	}
	type target struct {
		deployment string // only for plain, where every upgrade has a slot of its own
		pkg        pkgName
		version    string
	}
	taken, used := map[string]bool{}, map[target]bool{}
	for _, u := range plan {
		p := pkgName{u.Ecosystem, u.Package}
		pair := u.DeploymentID + " " + p.String()
		v, err := version.Parse(u.Ecosystem, u.Version)
		runs, ok := m.running[u.DeploymentID][p]
		if err != nil || !ok || taken[pair] || !open(u.DeploymentID) || v.Compare(runs) <= 0 {
			return fmt.Sprintf("rule 3: %+v", u)
		}
		if r := m.released(p, v); r == nil || r.yanked || r.version.String() != u.Version {
			return fmt.Sprintf("rule 3: %+v is not a release to move to", u)
		}
		taken[pair] = true
		t := target{pkg: p, version: u.Version}
		if u.Ecosystem == version.Plain {
			t.deployment = u.DeploymentID
		}
		used[t] = true
	}
	if len(used) > slots {
		return fmt.Sprintf("%d slots taken of %d", len(used), slots)
	}
	for pair := range m.opened {
		a := m.advisories[pair[1]]
		p := pkgName{a.Ecosystem, a.Package}
		if len(used) == slots || taken[pair[0]+" "+p.String()] || !open(pair[0]) {
			continue
		}
		for _, r := range m.releases[p] {
			if !r.yanked && !inside(a, r.version) && r.version.Compare(m.running[pair[0]][p]) > 0 {
				return fmt.Sprintf("rule 4: %s would close %v", r.version, pair)
			}
		}
	}
	return ""
}

func TestServiceAgreesWithTheSpecificationReadLiterally(t *testing.T) {
	for seed := range int64(30) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { compareWithModel(t, rand.New(rand.NewSource(seed))) })
	}
}

// Few packages and versions, many of them one version written in several ways.
var (
	modelPackages = []pkgName{{version.Crane, "a"}, {version.Heron, "a"}, {version.Plain, "a"}, {version.Plain, "b"}, {version.Wren, "a"}}
	modelVersions = map[version.Ecosystem][]string{
		version.Plain: {"0.8.0", "0.9.0", "0.10.0", "0.10.1", "1.0.0", "1.0.1", "1.9.0", "1.10.0"},
		version.Wren: {"1.0.0-rc", "1.0.0-rc.1", "1.0.0-rc.1+x", "1.0.0-1", "1.0.0", "1.0.0+a", "1.0.0+b.1", "1.1.0", "1.1.0+a", "1.1.0-b",
			"2.0.0", "2.0.0+00"},
		version.Heron: {"1", "1.0", "1.0.0", "0!1", "1.dev1", "1.0.dev1", "1.0rc2", "1.0.0rc2", "1.0.post1", "1.1", "1.1.0", "2.0", "1!0.1"},
		version.Crane: {"1.2", "01.2", "1.2-0", "0:1.2", "1.2~rc1", "1.2~rc1-0", "1.2-1", "1.2-01", "1.2a", "1.2a0", "1.2+b", "1.10", "1:0", "1:0-00"},
	}
)

func compareWithModel(t *testing.T, rng *rand.Rand) {
	g := newRig(t)
	m := &model{
		releases: map[pkgName][]*modelRelease{}, advisories: map[string]wire.Advisory{},
		exploited: map[string]bool{}, opened: map[[2]string]int64{},
		running:     map[string]map[pkgName]version.V{"d1": {}, "d2": {}, "d3": {}},
		criticality: map[string]int{"d1": 3, "d2": 5, "d3": 1},
		windows:     map[string][]int{"d1": {0}, "d2": {3, 0}, "d3": {0, 1, 2, 3, 4, 5, 6}},
		frozen:      map[string]map[int64]bool{"d1": {}, "d2": {}, "d3": {}},
	}
	somePackage := func() pkgName { return modelPackages[rng.Intn(len(modelPackages))] }
	someVersion := func(p pkgName) version.V {
		texts := modelVersions[p.ecosystem]
		v, err := version.Parse(p.ecosystem, texts[rng.Intn(len(texts))])
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	deployment := func() string { return fmt.Sprint("d", 1+rng.Intn(3)) }
	day := int64(0)
	for step := range 300 {
		if rng.Intn(3) == 0 {
			day += int64(rng.Intn(4))
		}
		var r wire.Response
		switch rng.Intn(10) {
		case 0, 1:
			p := somePackage()
			v := someVersion(p)
			r = g.post(feedToken, "releases", "", versionBody(string(p.ecosystem), p.name, v.String(), int(day)))
			if m.released(p, v) != nil {
				g.want(r, 409, "already_released")
				continue
			}
			m.releases[p] = append(m.releases[p], &modelRelease{version: v})
		case 2:
			p := somePackage()
			a := wire.Advisory{ID: fmt.Sprint("A", rng.Intn(40)), Ecosystem: p.ecosystem, Package: p.name, Severity: rng.Intn(101), Day: day}
			var ranges []string
			for range 1 + rng.Intn(2) {
				from, to := someVersion(p), someVersion(p)
				if from.Compare(to) > 0 {
					from, to = to, from
				}
				low, high := fmt.Sprintf("%q", from), fmt.Sprintf("%q", to)
				one := version.Range{Introduced: &from, Fixed: &to}
				if from.Compare(to) == 0 || rng.Intn(5) == 0 {
					one.Introduced, low = nil, "null"
				} else if rng.Intn(8) == 0 {
					one.Fixed, high = nil, "null"
				}
				a.Ranges = append(a.Ranges, one)
				ranges = append(ranges, fmt.Sprintf(`{"introduced":%s,"fixed":%s}`, low, high))
			}
			r = g.post(feedToken, "advisories", "", fmt.Sprintf(
				`{"advisory_id":%q,"ecosystem":%q,"package":%q,"ranges":[%s],"severity":%d,"likelihood":0,"day":%d}`,
				a.ID, a.Ecosystem, a.Package, strings.Join(ranges, ","), a.Severity, day))
			if _, known := m.advisories[a.ID]; known {
				g.want(r, 409, "already_exists")
				continue
			}
			m.advisories[a.ID] = a
		case 3:
			id := fmt.Sprint("A", rng.Intn(40))
			r = g.post(feedToken, "exploited", id, fmt.Sprintf(`{"day":%d}`, day))
			if _, known := m.advisories[id]; !known || m.exploited[id] {
				g.want(r, map[bool]int{true: 409, false: 404}[known], map[bool]string{true: "already_exploited", false: "not_found"}[known])
				continue
			}
			m.exploited[id] = true
		case 4, 5:
			d, runs, entries := deployment(), map[pkgName]version.V{}, []string{}
			unknown := false
			for _, i := range rng.Perm(len(modelPackages)) {
				p := modelPackages[i]
				if rng.Intn(3) == 0 {
					continue
				}
				v := someVersion(p)
				for range 20 { // mostly a version that is released, whatever its spelling
					if m.released(p, v) == nil {
						v = someVersion(p)
					}
				}
				if m.released(p, v) == nil && rng.Intn(6) > 0 {
					continue
				}
				unknown = unknown || m.released(p, v) == nil
				runs[p] = v
				entries = append(entries, fmt.Sprintf("%s %s", p, v))
			}
			r = g.post(scannerToken, "scans", d, scanBody(int(day), entries...))
			if unknown {
				g.want(r, 409, "unknown_release")
				continue
			}
			m.running[d] = runs
		case 6:
			d, c, w := deployment(), 1+rng.Intn(5), rng.Intn(7)
			r = g.post(opsToken, "changes", d, fmt.Sprintf(`{"day":%d,"criticality":%d,"windows":[%d,%d]}`, day, c, w, (w+1)%7))
			m.criticality[d], m.windows[d] = c, []int{w, (w + 1) % 7}
		case 7:
			slots := rng.Intn(6)
			r = g.post(opsToken, "plans", "", fmt.Sprintf(`{"day":%d,"slots":%d}`, day, slots))
			if r.Status == 409 {
				g.want(r, 409, "already_planned")
				continue
			}
			if broken := m.brokenRule(day, slots, decode[wire.PlanBody](g, r).Plan.Upgrades); broken != "" {
				t.Fatalf("step %d: %s", step, broken)
			}
		case 8:
			if rng.Intn(2) == 0 {
				continue
			}
			p := somePackage()
			v := someVersion(p)
			r = g.post(feedToken, "yanks", "", versionBody(string(p.ecosystem), p.name, v.String(), int(day)))
			release := m.released(p, v)
			if release == nil {
				g.want(r, 409, "unknown_release")
				continue
			}
			if release.yanked {
				g.want(r, 409, "already_yanked")
				continue
			}
			if got := decode[wire.YankBody](g, r).Yank.Version; got != release.version.String() {
				t.Fatalf("step %d: yanked %s, released as %s", step, got, release.version)
			}
			release.yanked = true
		case 9:
			d, from := deployment(), day+int64(rng.Intn(5))
			until := from + int64(rng.Intn(3))
			r = g.post(opsToken, "freezes", "", fmt.Sprintf(`{"deployment_id":%q,"from":%d,"until":%d,"day":%d}`, d, from, until, day))
			for f := from; f <= until; f++ {
				m.frozen[d][f] = true
			}
		}
		g.want(r, r.Status, "")
		m.update(day)
		switch rng.Intn(40) {
		case 0:
			g.restart()
		case 1:
			g.reimport()
		}
		for _, only := range []version.Ecosystem{"", version.Plain, version.Heron} {
			rows, sum := m.exposures(only)
			got := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Ecosystem: only})).Exposures
			if len(got)+len(rows) > 0 && !reflect.DeepEqual([]wire.ExposureView(got), rows) {
				t.Fatalf("step %d, ecosystem %q:\ngot  %+v\nwant %+v", step, only, got, rows)
			}
			if got := decode[wire.SummaryView](g, g.s.Summary(opsToken, nil, "")); got != sum {
				t.Fatalf("step %d: %+v, want %+v", step, got, sum)
			}
		}
	}
}
