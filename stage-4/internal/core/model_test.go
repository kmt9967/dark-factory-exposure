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

// model is the specification read literally and without care for speed: it keeps every accepted
// change, and for each read plays those that count from the start, in the order of their moments.
// The service must agree with it. It trusts only the order of versions, which has its own tests.
type model struct {
	day      int64
	accepted []modelChange // in the order they were accepted
	releases map[pkgName][]*modelRelease
	frozen   map[string]map[int64]bool // deployment and day
	now      modelFleet
	shown    map[[2]int64]modelFleet // what on has worked out since the last change
}

// modelChange is one accepted request.
type modelChange struct {
	day    int64
	change func(f modelFleet) // nil when it changes nothing that a read shows
	flag   string             // the advisory, when it is exploited since a day
	since  int64
}

// modelFleet is what changes from moment to moment.
type modelFleet struct {
	running     map[string]map[pkgName]version.V // as written in the scan
	lastScan    map[string]int64
	criticality map[string]int
	windows     map[string][]int
	advisories  map[string]modelAdvisory
	opened      map[[2]string]int64 // deployment and advisory
	acceptances map[[2]string][]span
	exploited   map[string]int64
}

type modelAdvisory struct {
	wire.Advisory
	amended, withdrawn *int64
}

type modelRelease struct {
	version  version.V
	yanked   bool
	requires []wire.Requirement
}

func newModel() *model {
	m := &model{
		releases: map[pkgName][]*modelRelease{},
		frozen:   map[string]map[int64]bool{"d1": {}, "d2": {}, "d3": {}},
	}
	m.accept(modelChange{})
	return m
}

// on returns the fleet as it was at the end of a day, as the service knew it at the end of
// another: as if the only requests made were those it accepted before it first accepted one with
// a day greater than known.
func (m *model) on(day, known int64) modelFleet {
	if f, done := m.shown[[2]int64{day, known}]; done {
		return f
	}
	f := modelFleet{
		running: map[string]map[pkgName]version.V{"d1": {}, "d2": {}, "d3": {}}, lastScan: map[string]int64{},
		criticality: map[string]int{"d1": 3, "d2": 5, "d3": 1},
		windows:     map[string][]int{"d1": {0}, "d2": {3, 0}, "d3": {0, 1, 2, 3, 4, 5, 6}},
		advisories:  map[string]modelAdvisory{}, opened: map[[2]string]int64{},
		acceptances: map[[2]string][]span{}, exploited: map[string]int64{},
	}
	made := m.accepted
	if i := slices.IndexFunc(made, func(c modelChange) bool { return c.day > known }); i >= 0 {
		made = made[:i]
	}
	for _, c := range made { // how an advisory was exploited is told for days before the flag
		if c.flag != "" {
			f.exploited[c.flag] = c.since
		}
	}
	made = slices.Clone(made)
	slices.SortStableFunc(made, func(a, b modelChange) int { return cmp.Compare(a.day, b.day) })
	for _, c := range made {
		if c.day <= day && c.change != nil {
			c.change(f)
			f.open(c.day)
		}
	}
	m.shown[[2]int64{day, known}] = f
	return f
}

// open opens and closes exposures after a change of a day.
func (f modelFleet) open(day int64) {
	for d, runs := range f.running {
		for id, a := range f.advisories {
			pair := [2]string{d, id}
			v, affected := runs[pkgName{a.Ecosystem, a.Package}]
			_, was := f.opened[pair]
			switch holds := affected && inside(a, v); {
			case holds && !was:
				f.opened[pair] = day
			case !holds:
				delete(f.opened, pair)
			}
		}
	}
}

// acceptedUntil is the highest until of the acceptances that cover a day, or nil.
func (f modelFleet) acceptedUntil(pair [2]string, day int64) (until *int64) {
	for _, a := range f.acceptances[pair] {
		if a.from <= day && day <= a.until && (until == nil || a.until > *until) {
			until = &a.until
		}
	}
	return until
}

// accept follows a request that was accepted.
func (m *model) accept(c modelChange) {
	m.accepted = append(m.accepted, c)
	m.day = max(m.day, c.day)
	m.shown = map[[2]int64]modelFleet{}
	m.now = m.on(m.day, m.day)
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

func inside(a modelAdvisory, v version.V) bool {
	return a.withdrawn == nil && slices.ContainsFunc(a.Ranges, func(r version.Range) bool { return r.Contains(v) })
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

// exposures returns what was open at the end of a day, as known at the end of another, in an
// ecosystem or in all.
func (m *model) exposures(day, known int64, only version.Ecosystem) (rows []wire.ExposureView, sum wire.SummaryView) {
	sum.Day = day
	f := m.on(day, known)
	for pair, opened := range f.opened {
		a := f.advisories[pair[1]]
		p := pkgName{a.Ecosystem, a.Package}
		due := int64(180)
		for severity, days := range map[int]int64{40: 90, 70: 30, 90: 7} {
			if a.Severity >= severity {
				due = min(due, days)
			}
		}
		since, exploited := f.exploited[pair[1]]
		accepted := f.acceptedUntil(pair, day)
		runs := f.running[pair[0]]
		row := wire.ExposureView{DeploymentID: pair[0], AdvisoryID: pair[1], Ecosystem: a.Ecosystem, Package: a.Package,
			Version: runs[p].String(), Via: append([]string{}, m.via(runs, p)...),
			OpenedDay: opened, FixBy: opened + due,
			Exploited: exploited && since <= day, Overdue: accepted == nil && day > opened+due, AcceptedUntil: accepted}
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
		if accepted == nil {
			sum.Risk += w
		}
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
	f := m.on(day, m.day)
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

// exposing returns the advisories with an open exposure of the package on the deployment that is
// not accepted.
func (p *modelPlan) exposing(d string, pkg pkgName) (found []modelAdvisory) {
	for pair := range p.now.opened {
		if a := p.now.advisories[pair[1]]; pair[0] == d && pkg == (pkgName{a.Ecosystem, a.Package}) && p.now.acceptedUntil(pair, p.day) == nil {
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
		closed := closes || slices.ContainsFunc(open, func(a modelAdvisory) bool { return !inside(a, r.version) })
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
		accepted := modelChange{day: day}
		someAdvisory := func() (id string, a modelAdvisory, known bool) {
			id = fmt.Sprint("A", rng.Intn(25))
			a, known = m.now.advisories[id]
			return id, a, known
		}
		switch rng.Intn(13) {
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
			a := wire.Advisory{ID: fmt.Sprint("A", rng.Intn(25)), Ecosystem: p.ecosystem, Package: p.name, Severity: rng.Intn(101), Day: day}
			var ranges []string
			for range 1 + rng.Intn(2) {
				one, text := someRange(p)
				a.Ranges = append(a.Ranges, one)
				ranges = append(ranges, text)
			}
			r = g.post(feedToken, "advisories", "", fmt.Sprintf(
				`{"advisory_id":%q,"ecosystem":%q,"package":%q,"ranges":[%s],"severity":%d,"likelihood":0,"day":%d}`,
				a.ID, a.Ecosystem, a.Package, strings.Join(ranges, ","), a.Severity, day))
			if _, known := m.now.advisories[a.ID]; known {
				g.want(r, 409, "already_exists")
				continue
			}
			accepted.change = func(f modelFleet) { f.advisories[a.ID] = modelAdvisory{Advisory: a} }
		case 3:
			id, a, known := someAdvisory()
			_, flagged := m.now.exploited[id]
			accepted.flag, accepted.since = id, day
			body := fmt.Sprintf(`{"day":%d}`, day)
			if rng.Intn(2) == 0 {
				accepted.since = max(0, day-rng.Int63n(30))
				body = fmt.Sprintf(`{"day":%d,"since":%d}`, day, accepted.since)
			}
			r = g.post(feedToken, "exploited", id, body)
			if status, code := func() (int, string) {
				switch {
				case !known:
					return 404, "not_found"
				case a.withdrawn != nil:
					return 409, "withdrawn"
				case flagged:
					return 409, "already_exploited"
				case accepted.since < a.Day:
					return 409, "before_publication"
				}
				return 200, ""
			}(); code != "" {
				g.want(r, status, code)
				continue
			}
		case 10:
			id, a, known := someAdvisory()
			body, change := fmt.Sprintf(`{"day":%d`, day), a
			what := rng.Intn(3) // 0: both
			if what != 1 {
				change.Ranges = nil
				var texts []string
				for range 1 + rng.Intn(2) {
					one, text := someRange(pkgName{cmp.Or(a.Ecosystem, version.Plain), a.Package})
					change.Ranges, texts = append(change.Ranges, one), append(texts, text)
				}
				body += `,"ranges":[` + strings.Join(texts, ",") + "]"
			}
			if what != 2 {
				change.Severity = rng.Intn(101)
				body += fmt.Sprintf(`,"severity":%d`, change.Severity)
			}
			change.amended = &accepted.day
			r = g.post(feedToken, "amendments", id, body+"}")
			if !known || a.withdrawn != nil {
				g.want(r, map[bool]int{true: 409, false: 404}[known], map[bool]string{true: "withdrawn", false: "not_found"}[known])
				continue
			}
			accepted.change = func(f modelFleet) { f.advisories[id] = change }
		case 11:
			id, a, known := someAdvisory()
			if rng.Intn(3) > 0 {
				continue
			}
			r = g.post(feedToken, "withdrawal", id, fmt.Sprintf(`{"day":%d}`, day))
			if !known || a.withdrawn != nil {
				g.want(r, map[bool]int{true: 409, false: 404}[known], map[bool]string{true: "withdrawn", false: "not_found"}[known])
				continue
			}
			a.withdrawn = &accepted.day
			accepted.change = func(f modelFleet) { f.advisories[id] = a }
		case 12:
			d, until := deployment(), day+rng.Int63n(20)
			id, _, _ := someAdvisory()
			for pair := range m.now.opened { // mostly one that there is
				if rng.Intn(4) > 0 {
					d, id = pair[0], pair[1]
				}
				break
			}
			pair := [2]string{d, id}
			r = g.post(opsToken, "acceptances", "", fmt.Sprintf(`{"deployment_id":%q,"advisory_id":%q,"until":%d,"day":%d}`, d, id, until, day))
			if _, open := m.now.opened[pair]; !open {
				g.want(r, 409, "not_exposed")
				continue
			}
			accepted.change = func(f modelFleet) { f.acceptances[pair] = append(f.acceptances[pair], span{accepted.day, until}) }
		case 4, 5:
			d, runs, entries := deployment(), map[pkgName]version.V{}, []string{}
			if rng.Intn(2) == 0 {
				accepted.day = max(0, day-rng.Int63n(17))
			}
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
			r = g.post(scannerToken, "scans", d, scanBody(int(accepted.day), entries...))
			if accepted.day < m.day-14 {
				g.want(r, 409, "stale_time")
				continue
			}
			if unknown {
				g.want(r, 409, "unknown_release")
				continue
			}
			accepted.change = func(f modelFleet) { f.running[d], f.lastScan[d] = runs, accepted.day }
		case 6:
			d, c, w := deployment(), 1+rng.Intn(5), rng.Intn(7)
			r = g.post(opsToken, "changes", d, fmt.Sprintf(`{"day":%d,"criticality":%d,"windows":[%d,%d]}`, day, c, w, (w+1)%7))
			accepted.change = func(f modelFleet) { f.criticality[d], f.windows[d] = c, []int{w, (w + 1) % 7} }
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
		m.accept(accepted)
		switch rng.Intn(40) {
		case 0:
			g.restart()
		case 1:
			g.reimport()
		}
		for id, a := range m.now.advisories {
			got := decode[wire.AdvisoryBody](g, g.s.Advisory(opsToken, id)).Advisory
			if want := m.advisory(a); !reflect.DeepEqual(got, want) {
				t.Fatalf("step %d:\ngot  %+v\nwant %+v", step, got, want)
			}
		}
		compareOn(g, m, wire.Moment{})
		for _, asOf := range []int64{m.day, rng.Int63n(m.day + 1), max(0, m.day-rng.Int63n(20))} {
			known := asOf + rng.Int63n(m.day-asOf+1)
			compareOn(g, m, wire.Moment{AsOf: &asOf})
			compareOn(g, m, wire.Moment{AsOf: &asOf, Known: &known})
		}
		if got, want := decode[wire.SummaryView](g, g.s.Summary(opsToken, wire.Moment{}, "")), m.day; got.Day != want {
			t.Fatalf("step %d: a summary of day %d, want %d", step, got.Day, want)
		}
	}
}

// advisory shows an advisory as it is now.
func (m *model) advisory(a modelAdvisory) wire.AdvisoryView {
	view := wire.AdvisoryView{ID: a.ID, Ecosystem: a.Ecosystem, Package: a.Package, Ranges: wire.Ranges(a.Ranges),
		Severity: a.Severity, Likelihood: a.Likelihood, PublishedDay: a.Day, AmendedDay: a.amended, WithdrawnDay: a.withdrawn}
	if since, flagged := m.now.exploited[a.ID]; flagged {
		view.ExploitedDay = &since
	}
	return view
}

// compareOn compares all reads of one moment.
func compareOn(g *rig, m *model, at wire.Moment) {
	g.t.Helper()
	day, known := m.day, m.day
	if at.AsOf != nil {
		day = *at.AsOf
	}
	if at.Known != nil {
		known = *at.Known
	}
	for _, only := range []version.Ecosystem{"", version.Plain, version.Heron} {
		rows, sum := m.exposures(day, known, only)
		got := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Ecosystem: only, Moment: at})).Exposures
		if len(got)+len(rows) > 0 && !reflect.DeepEqual([]wire.ExposureView(got), rows) {
			g.t.Fatalf("end of day %d known on day %d, now %d, ecosystem %q:\ngot  %+v\nwant %+v", day, known, m.day, only, got, rows)
		}
		if got := decode[wire.SummaryView](g, g.s.Summary(opsToken, at, "")); got != sum {
			g.t.Fatalf("end of day %d known on day %d, now %d: %+v, want %+v", day, known, m.day, got, sum)
		}
		if len(rows) < 2 {
			continue
		}
		first := rows[len(rows)/2-1]
		page := decode[wire.ExposuresBody](g, g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 1, Ecosystem: only, Moment: at,
			AfterDeployment: first.DeploymentID, AfterAdvisory: first.AdvisoryID}))
		if !reflect.DeepEqual(page.Exposures[0], rows[len(rows)/2]) || page.HasMore != (len(rows)/2+1 < len(rows)) {
			g.t.Fatalf("end of day %d, after %+v: %+v", day, first, page)
		}
	}
	if at.Known != nil {
		return
	}
	for d := range m.now.running {
		got := decode[wire.DeploymentBody](g, g.s.Deployment(opsToken, d, at.AsOf, "")).Deployment
		if want := m.deployment(d, day); !reflect.DeepEqual(got, want) {
			g.t.Fatalf("end of day %d on day %d:\ngot  %+v\nwant %+v", day, m.day, got, want)
		}
	}
}
