package core

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"

	"exposure/internal/version"
	"exposure/internal/wire"
)

// model is the specification read literally and without care for speed: after every request it
// works out from scratch which pairs are exposed. The service must agree with it.
type model struct {
	day         int64
	releases    map[string]map[version.V]bool
	advisories  map[string]wire.Advisory
	exploited   map[string]bool
	running     map[string]map[string]version.V
	criticality map[string]int
	windows     map[string][]int
	opened      map[[2]string]int64 // deployment and advisory
}

func (m *model) holds(deployment string, a wire.Advisory) bool {
	v, runs := m.running[deployment][a.Package]
	for _, r := range a.Ranges {
		if runs && r.Contains(v) {
			return true
		}
	}
	return false
}

func (m *model) update(day int64) {
	m.day = day
	for d := range m.running {
		for id, a := range m.advisories {
			pair := [2]string{d, id}
			_, was := m.opened[pair]
			switch holds := m.holds(d, a); {
			case holds && !was:
				m.opened[pair] = day
			case !holds:
				delete(m.opened, pair)
			}
		}
	}
}

func (m *model) exposures() (rows []wire.ExposureView, sum wire.SummaryView) {
	sum.Day = m.day
	for pair, opened := range m.opened {
		a := m.advisories[pair[1]]
		due := map[bool]int64{true: 7}[a.Severity >= 90]
		if due == 0 {
			due = 180
			if a.Severity >= 70 {
				due = 30
			} else if a.Severity >= 40 {
				due = 90
			}
		}
		row := wire.ExposureView{DeploymentID: pair[0], AdvisoryID: pair[1], Package: a.Package,
			Version: m.running[pair[0]][a.Package].String(), OpenedDay: opened, FixBy: opened + due,
			Exploited: m.exploited[pair[1]], Overdue: m.day > opened+due}
		rows = append(rows, row)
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
		for _, w := range m.windows[d] {
			if int64(w) == day%7 {
				return true
			}
		}
		return false
	}
	taken := map[[2]string]bool{}
	for _, u := range plan {
		pair := [2]string{u.DeploymentID, u.Package}
		v, err := version.Parse(u.Version)
		runs, ok := m.running[u.DeploymentID][u.Package]
		if err != nil || !ok || taken[pair] || !open(u.DeploymentID) ||
			!m.releases[u.Package][v] || v.Compare(runs) <= 0 {
			return fmt.Sprintf("rule 3: %+v", u)
		}
		taken[pair] = true
	}
	if len(plan) > slots {
		return "too many upgrades"
	}
	for pair := range m.opened {
		a := m.advisories[pair[1]]
		if len(plan) == slots || taken[[2]string{pair[0], a.Package}] || !open(pair[0]) {
			continue
		}
		for v := range m.releases[a.Package] {
			inside := false
			for _, r := range a.Ranges {
				inside = inside || r.Contains(v)
			}
			if !inside && v.Compare(m.running[pair[0]][a.Package]) > 0 {
				return fmt.Sprintf("rule 4: %s would close %v", v, pair)
			}
		}
	}
	return ""
}

func TestServiceAgreesWithTheSpecificationReadLiterally(t *testing.T) {
	for seed := range int64(20) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { compareWithModel(t, rand.New(rand.NewSource(seed))) })
	}
}

func compareWithModel(t *testing.T, rng *rand.Rand) {
	g := newRig(t)
	m := &model{
		releases: map[string]map[version.V]bool{}, advisories: map[string]wire.Advisory{},
		exploited: map[string]bool{}, opened: map[[2]string]int64{},
		running:     map[string]map[string]version.V{"d1": {}, "d2": {}, "d3": {}},
		criticality: map[string]int{"d1": 3, "d2": 5, "d3": 1},
		windows:     map[string][]int{"d1": {0}, "d2": {3, 0}, "d3": {0, 1, 2, 3, 4, 5, 6}},
	}
	someVersion := func() version.V {
		return version.V{Major: uint32(rng.Intn(2)), Minor: uint32(8 + rng.Intn(4)), Patch: uint32(rng.Intn(2))}
	}
	pkg := func() string { return string(rune('a' + rng.Intn(3))) }
	deployment := func() string { return fmt.Sprint("d", 1+rng.Intn(3)) }
	day := int64(0)
	for step := range 250 {
		if rng.Intn(3) == 0 {
			day += int64(rng.Intn(4))
		}
		var r wire.Response
		switch rng.Intn(8) {
		case 0, 1:
			p, v := pkg(), someVersion()
			r = g.post(feedToken, "releases", "", fmt.Sprintf(`{"package":%q,"version":%q,"day":%d}`, p, v, day))
			if m.releases[p][v] {
				g.want(r, 409, "already_released")
				continue
			}
			if m.releases[p] == nil {
				m.releases[p] = map[version.V]bool{}
			}
			m.releases[p][v] = true
		case 2:
			a := wire.Advisory{ID: fmt.Sprint("A", rng.Intn(40)), Package: pkg(), Severity: rng.Intn(101), Day: day}
			for range 1 + rng.Intn(2) {
				from, to := someVersion(), someVersion()
				if from.Compare(to) > 0 {
					from, to = to, from
				}
				one := version.Range{Introduced: &from, Fixed: &to}
				if from == to || rng.Intn(5) == 0 {
					one.Introduced = nil
				} else if rng.Intn(8) == 0 {
					one.Fixed = nil
				}
				a.Ranges = append(a.Ranges, one)
			}
			ranges, _ := json.Marshal(a.Ranges)
			r = g.post(feedToken, "advisories", "", fmt.Sprintf(
				`{"advisory_id":%q,"package":%q,"ranges":%s,"severity":%d,"likelihood":0,"day":%d}`,
				a.ID, a.Package, ranges, a.Severity, day))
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
			d, runs, entries := deployment(), map[string]version.V{}, []string{}
			unknown := false
			for _, p := range []string{"c", "a", "b"} {
				if rng.Intn(3) > 0 {
					runs[p] = someVersion()
					for v := range m.releases[p] {
						if rng.Intn(3) > 0 {
							runs[p] = v
						}
					}
					unknown = unknown || !m.releases[p][runs[p]]
					entries = append(entries, fmt.Sprintf(`{"package":%q,"version":%q}`, p, runs[p]))
				}
			}
			r = g.post(scannerToken, "scans", d, fmt.Sprintf(`{"day":%d,"packages":[%s]}`, day, strings.Join(entries, ",")))
			if unknown {
				g.want(r, 409, "unknown_release")
				continue
			}
			m.running[d] = runs
		case 6:
			d, c, w := deployment(), 1+rng.Intn(5), rng.Intn(7)
			r = g.post(opsToken, "changes", d, fmt.Sprintf(`{"day":%d,"criticality":%d,"windows":[%d]}`, day, c, w))
			m.criticality[d], m.windows[d] = c, []int{w}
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
		}
		g.want(r, r.Status, "")
		m.update(day)
		switch rng.Intn(40) {
		case 0:
			g.restart()
		case 1:
			g.reimport()
		}
		rows, sum := m.exposures()
		if got := g.exposures(); len(got)+len(rows) > 0 && !reflect.DeepEqual(got, rows) {
			t.Fatalf("step %d:\ngot  %+v\nwant %+v", step, got, rows)
		}
		if got := decode[wire.SummaryView](g, g.s.Summary(opsToken)); got != sum {
			t.Fatalf("step %d: %+v, want %+v", step, got, sum)
		}
	}
}
