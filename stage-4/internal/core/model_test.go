package core

import (
	"cmp"
	"fmt"
	"maps"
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
// works out from scratch which pairs are exposed, and keeps what every day ended with. The
// service must agree with it. It trusts only the order of versions, which has its own tests.
type model struct {
	day        int64
	releases   map[pkgName][]*modelRelease
	advisories map[string]wire.Advisory
	exploited  map[string]int64
	frozen     map[string]map[int64]bool // deployment and day
	now        modelFleet
	past       map[int64]modelFleet // by day, what its last request left
}

// modelFleet is what changes from day to day.
type modelFleet struct {
	running     map[string]map[pkgName]version.V // as written in the scan
	lastScan    map[string]int64
	criticality map[string]int
	windows     map[string][]int
	opened      map[[2]string]int64 // deployment and advisory
}

type modelRelease struct {
	version  version.V
	yanked   bool
	requires []wire.Requirement
}

func newModel() *model {
	return &model{
		releases: map[pkgName][]*modelRelease{}, advisories: map[string]wire.Advisory{},
		exploited: map[string]int64{}, past: map[int64]modelFleet{},
		frozen: map[string]map[int64]bool{"d1": {}, "d2": {}, "d3": {}},
		now: modelFleet{
			running: map[string]map[pkgName]version.V{"d1": {}, "d2": {}, "d3": {}}, lastScan: map[string]int64{},
			criticality: map[string]int{"d1": 3, "d2": 5, "d3": 1},
			windows:     map[string][]int{"d1": {0}, "d2": {3, 0}, "d3": {0, 1, 2, 3, 4, 5, 6}},
			opened:      map[[2]string]int64{},
		},
	}
}

// on returns the fleet as it stood at the end of a day.
func (m *model) on(day int64) modelFleet {
	for ; ; day-- {
		if f, changed := m.past[day]; changed {
			return f
		}
	}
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

// update follows a request of a day.
func (m *model) update(day int64) {
	m.day = day
	for d, runs := range m.now.running {
		for id, a := range m.advisories {
			pair := [2]string{d, id}
			v, affected := runs[pkgName{a.Ecosystem, a.Package}]
			_, was := m.now.opened[pair]
			switch holds := affected && inside(a, v); {
			case holds && !was:
				m.now.opened[pair] = day
			case !holds:
				delete(m.now.opened, pair)
			}
		}
	}
	m.past[day] = modelFleet{ // the packages of a scan and the windows are never changed in place
		maps.Clone(m.now.running), maps.Clone(m.now.lastScan), maps.Clone(m.now.criticality),
		maps.Clone(m.now.windows), maps.Clone(m.now.opened),
	}
}

// via names the top-level packages that the package can be reached from.
func (m *model) via(runs map[pkgName]version.V, target pkgName) (names []string) {
	requires := func(holder, p pkgName) bool {
		return holder.ecosystem == p.ecosystem && slices.ContainsFunc(m.released(holder, runs[holder]).requires,
			func(r wire.Requirement) bool { return r.Package == p.name })
	}
	reaches := map[pkgName]bool{target: true}
	for grown := true; grown; {
		grown = false
		for holder := range runs {
			for p := range reaches {
				if !reaches[holder] && requires(holder, p) {
					reaches[holder], grown = true, true
				}
			}
		}
	}
	for p := range reaches {
		top := true
		for holder := range runs {
			top = top && !requires(holder, p)
		}
		if top {
			names = append(names, p.name)
		}
	}
	slices.Sort(names)
	return names
}

// exposures returns what was open at the end of a day, in an ecosystem or in all.
func (m *model) exposures(day int64, only version.Ecosystem) (rows []wire.ExposureView, sum wire.SummaryView) {
	sum.Day = day
	f := m.on(day)
	for pair, opened := range f.opened {
		a := m.advisories[pair[1]]
		p := pkgName{a.Ecosystem, a.Package}
		due := int64(180)
		for severity, days := range map[int]int64{40: 90, 70: 30, 90: 7} {
			if a.Severity >= severity {
				due = min(due, days)
			}
		}
		flagged, exploited := m.exploited[pair[1]]
		runs := f.running[pair[0]]
		row := wire.ExposureView{DeploymentID: pair[0], AdvisoryID: pair[1], Ecosystem: a.Ecosystem, Package: a.Package,
			Version: runs[p].String(), Via: append([]string{}, m.via(runs, p)...),
			OpenedDay: opened, FixBy: opened + due,
			Exploited: exploited && flagged <= day, Overdue: day > opened+due}
		if only == "" || a.Ecosystem == only {
			rows = append(rows, row)
		}
		w := int64(f.criticality[pair[0]] * a.Severity)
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

// deployment shows a deployment at the end of a day.
func (m *model) deployment(id string, day int64) wire.DeploymentView {
	f := m.on(day)
	view := wire.DeploymentView{ID: id, TeamID: map[string]string{"d1": "t1", "d2": "t2", "d3": "t1"}[id],
		Criticality: f.criticality[id], Windows: f.windows[id], Packages: []wire.RunningView{}}
	if scanned, ok := f.lastScan[id]; ok {
		view.LastScanDay = &scanned
	}
	for p, v := range f.running[id] {
		view.Packages = append(view.Packages, wire.RunningView{Ecosystem: p.ecosystem, Package: p.name, Version: v.String()})
	}
	slices.SortFunc(view.Packages, func(a, b wire.RunningView) int {
		return cmp.Or(strings.Compare(string(a.Ecosystem), string(b.Ecosystem)), strings.Compare(a.Package, b.Package))
	})
	return view
}

// modelPlan is a plan whose upgrades are checked one after the other.
type modelPlan struct {
	*model
	day   int64
	slots int
	moves map[string]map[pkgName]*modelRelease // by deployment
}

func (p *modelPlan) open(d string) bool {
	return slices.Contains(p.now.windows[d], int(p.day%7)) && !p.frozen[d][p.day]
}

// cost is the number of slots that all moves take.
func (p *modelPlan) cost() int {
	type target struct {
		deployment string // only for plain, where every upgrade has a slot of its own
		pkg        pkgName
		release    *modelRelease
	}
	used := map[target]bool{}
	for d, moves := range p.moves {
		for pkg, r := range moves {
			t := target{pkg: pkg, release: r}
			if pkg.ecosystem == version.Plain {
				t.deployment = d
			}
			used[t] = true
		}
	}
	return len(used)
}

// requirementsHold is the third sentence of rule 3 for a deployment.
func (p *modelPlan) requirementsHold(d string) bool {
	runs := map[pkgName]*modelRelease{}
	for pkg, v := range p.now.running[d] {
		runs[pkg] = p.released(pkg, v)
	}
	maps.Copy(runs, p.moves[d])
	for holder, r := range runs {
		for _, q := range r.requires {
			required := pkgName{holder.ecosystem, q.Package}
			if p.moves[d][holder] == nil && p.moves[d][required] == nil {
				continue
			}
			if runs[required] == nil || !q.Range.Contains(runs[required].version) {
				return false
			}
		}
	}
	return true
}

// exposing returns the advisories with an open exposure of the package on the deployment.
func (p *modelPlan) exposing(d string, pkg pkgName) (found []wire.Advisory) {
	for pair := range p.now.opened {
		if a := p.advisories[pair[1]]; pair[0] == d && pkg == (pkgName{a.Ecosystem, a.Package}) {
			found = append(found, a)
		}
	}
	return found
}

// closable tries every set of further upgrades of some packages of a deployment, and tells
// whether one that rule 3 allows closes an exposure.
func (p *modelPlan) closable(d string, packages []pkgName, closes bool) bool {
	if len(packages) == 0 {
		return closes && p.cost() <= p.slots && p.requirementsHold(d)
	}
	pkg, rest := packages[0], packages[1:]
	if p.closable(d, rest, closes) {
		return true
	}
	runs, ok := p.now.running[d][pkg]
	if !ok || p.moves[d][pkg] != nil {
		return false
	}
	defer delete(p.moves[d], pkg)
	open := p.exposing(d, pkg)
	for _, r := range p.releases[pkg] {
		if r.yanked || r.version.Compare(runs) <= 0 {
			continue
		}
		p.moves[d][pkg] = r
		closed := closes || slices.ContainsFunc(open, func(a wire.Advisory) bool { return !inside(a, r.version) })
		if p.closable(d, rest, closed) {
			return true
		}
	}
	return false
}

// brokenRule says how a plan breaks rule 3 or 4 of §1, or "".
func (m *model) brokenRule(day int64, slots int, plan []wire.UpgradeView) string {
	p := &modelPlan{m, day, slots, map[string]map[pkgName]*modelRelease{"d1": {}, "d2": {}, "d3": {}}}
	for _, u := range plan {
		pkg := pkgName{u.Ecosystem, u.Package}
		v, err := version.Parse(u.Ecosystem, u.Version)
		runs, ok := m.now.running[u.DeploymentID][pkg]
		if err != nil || !ok || p.moves[u.DeploymentID][pkg] != nil || !p.open(u.DeploymentID) || v.Compare(runs) <= 0 {
			return fmt.Sprintf("rule 3: %+v", u)
		}
		r := m.released(pkg, v)
		if r == nil || r.yanked || r.version.String() != u.Version {
			return fmt.Sprintf("rule 3: %+v is not a release to move to", u)
		}
		p.moves[u.DeploymentID][pkg] = r
	}
	for d := range p.moves {
		if !p.requirementsHold(d) {
			return fmt.Sprintf("rule 3: requirements of %s in %+v", d, plan)
		}
	}
	if p.cost() > slots {
		return fmt.Sprintf("%d slots taken of %d", p.cost(), slots)
	}
	if p.cost() == slots {
		return ""
	}
	for d := range p.moves {
		for _, e := range ecosystems {
			// Requirements stay within an ecosystem, so a set that closes one has a part that does.
			packages := slices.DeleteFunc(slices.Clone(modelPackages), func(n pkgName) bool { return n.ecosystem != e })
			exposed := slices.ContainsFunc(packages, func(n pkgName) bool { return len(p.exposing(d, n)) > 0 })
			if exposed && p.open(d) && p.closable(d, packages, false) {
				return fmt.Sprintf("rule 4: upgrades of %s in %s would close an exposure", d, e)
			}
		}
	}
	return ""
}

func TestServiceAgreesWithTheSpecificationReadLiterally(t *testing.T) {
	for seed := range int64(30) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { t.Parallel(); compareWithModel(t, rand.New(rand.NewSource(seed))) })
	}
}

// Few packages and versions, many of them one version written in several ways.
var (
	modelPackages = []pkgName{
		{version.Crane, "a"}, {version.Heron, "a"}, {version.Heron, "b"}, {version.Plain, "a"}, {version.Plain, "b"},
		{version.Plain, "c"}, {version.Wren, "a"}, {version.Wren, "b"}, {version.Wren, "c"},
	}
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
	m := newModel()
	m.update(0)
	somePackage := func() pkgName { return modelPackages[rng.Intn(len(modelPackages))] }
	someVersion := func(p pkgName) version.V {
		texts := modelVersions[p.ecosystem]
		v, err := version.Parse(p.ecosystem, texts[rng.Intn(len(texts))])
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// someRange returns a range and its JSON.
	someRange := func(p pkgName) (version.Range, string) {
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
		return one, fmt.Sprintf(`{"introduced":%s,"fixed":%s}`, low, high)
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
			var requires []wire.Requirement
			var texts []string
			for _, q := range modelPackages {
				if q != p && q.ecosystem == p.ecosystem && rng.Intn(3) == 0 {
					one, text := someRange(q)
					requires = append(requires, wire.Requirement{Package: q.name, Range: one})
					texts = append(texts, fmt.Sprintf(`{"package":%q,"range":%s}`, q.name, text))
				}
			}
			r = g.post(feedToken, "releases", "", fmt.Sprintf(`{"ecosystem":%q,"package":%q,"version":%q,"day":%d,"requires":[%s]}`,
				p.ecosystem, p.name, v, day, strings.Join(texts, ",")))
			if m.released(p, v) != nil {
				g.want(r, 409, "already_released")
				continue
			}
			m.releases[p] = append(m.releases[p], &modelRelease{version: v, requires: requires})
		case 2:
			p := somePackage()
			a := wire.Advisory{ID: fmt.Sprint("A", rng.Intn(40)), Ecosystem: p.ecosystem, Package: p.name, Severity: rng.Intn(101), Day: day}
			var ranges []string
			for range 1 + rng.Intn(2) {
				one, text := someRange(p)
				a.Ranges = append(a.Ranges, one)
				ranges = append(ranges, text)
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
			_, known := m.advisories[id]
			if _, flagged := m.exploited[id]; !known || flagged {
				g.want(r, map[bool]int{true: 409, false: 404}[known], map[bool]string{true: "already_exploited", false: "not_found"}[known])
				continue
			}
			m.exploited[id] = day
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
			m.now.running[d], m.now.lastScan[d] = runs, day
		case 6:
			d, c, w := deployment(), 1+rng.Intn(5), rng.Intn(7)
			r = g.post(opsToken, "changes", d, fmt.Sprintf(`{"day":%d,"criticality":%d,"windows":[%d,%d]}`, day, c, w, (w+1)%7))
			m.now.criticality[d], m.now.windows[d] = c, []int{w, (w + 1) % 7}
		case 7:
			slots := rng.Intn(6)
			comparePlansWithoutMemory(g, m, slots)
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
		for _, asOf := range []int64{day, rng.Int63n(day + 1), max(0, day-rng.Int63n(5))} {
			compareOn(g, m, asOf)
		}
		if got, want := decode[wire.SummaryView](g, g.s.Summary(opsToken, wire.Moment{}, "")), m.day; got.Day != want {
			t.Fatalf("step %d: a summary of day %d, want %d", step, got.Day, want)
		}
	}
}

// compareOn compares all reads of the end of a day. On the highest accepted day the same answer
// must come without as_of.
func compareOn(g *rig, m *model, day int64) {
	g.t.Helper()
	asOfs := []*int64{&day}
	if day == m.day {
		asOfs = append(asOfs, nil)
	}
	for _, asOf := range asOfs {
		for _, only := range []version.Ecosystem{"", version.Plain, version.Heron} {
			rows, sum := m.exposures(day, only)
			got := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Ecosystem: only, Moment: wire.Moment{AsOf: asOf}})).Exposures
			if len(got)+len(rows) > 0 && !reflect.DeepEqual([]wire.ExposureView(got), rows) {
				g.t.Fatalf("end of day %d on day %d, ecosystem %q:\ngot  %+v\nwant %+v", day, m.day, only, got, rows)
			}
			if got := decode[wire.SummaryView](g, g.s.Summary(opsToken, wire.Moment{AsOf: asOf}, "")); got != sum {
				g.t.Fatalf("end of day %d on day %d: %+v, want %+v", day, m.day, got, sum)
			}
			if len(rows) < 2 {
				continue
			}
			first := rows[len(rows)/2-1]
			page := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 1, Ecosystem: only, Moment: wire.Moment{AsOf: asOf},
				AfterDeployment: first.DeploymentID, AfterAdvisory: first.AdvisoryID}))
			if !reflect.DeepEqual(page.Exposures[0], rows[len(rows)/2]) || page.HasMore != (len(rows)/2+1 < len(rows)) {
				g.t.Fatalf("end of day %d, after %+v: %+v", day, first, page)
			}
		}
		for d := range m.now.running {
			got := decode[wire.DeploymentBody](g, g.s.Deployment(opsToken, d, asOf, "")).Deployment
			if want := m.deployment(d, day); !reflect.DeepEqual(got, want) {
				g.t.Fatalf("end of day %d on day %d:\ngot  %+v\nwant %+v", day, m.day, got, want)
			}
		}
	}
}
