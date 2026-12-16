package core

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"exposure/internal/rules"
	"exposure/internal/version"
	"exposure/internal/wire"
)

// TestLimits plays the largest data volume of §2 and prints what every operation costs. It
// takes a minute or so, and runs only when asked for, with the CPUs and memory of §2:
//
//	docker run --rm --cpus 2 --memory 3g -e EXPOSURE_LIMITS=1 -v "$PWD":/src -w /src \
//	    golang:1.25 go test -run TestLimits -v ./internal/core
//
// With EXPOSURE_LIMITS_DOC, the path of an exported state, it plans on that one too.
func TestLimits(t *testing.T) {
	if os.Getenv("EXPOSURE_LIMITS") == "" {
		t.Skip("set EXPOSURE_LIMITS=1 to measure")
	}
	t.Run("full quarter", func(t *testing.T) { fullQuarter(t) })
	for _, e := range []version.Ecosystem{version.Plain, version.Crane} {
		t.Run("one package for all, "+string(e), func(t *testing.T) { onePackageForAll(t, e) })
	}
	// 30 groups of 10 deployments that run the same versions, and no two that do.
	t.Run("same packages, groups", func(t *testing.T) { samePackagesForAll(t, inGroups) })
	t.Run("same packages, all different", func(t *testing.T) { samePackagesForAll(t, allDifferent) })
	if path := os.Getenv("EXPOSURE_LIMITS_DOC"); path != "" {
		t.Run("saved state", func(t *testing.T) { savedState(t, path) })
	}
	t.Run("every scan changes everything", func(t *testing.T) { scansChangeEverything(t) })
	t.Run("all exposures come and go", func(t *testing.T) { comeAndGo(t) })
	t.Run("scans come late", func(t *testing.T) { scansComeLate(t) })
	t.Run("late scans and amendments", func(t *testing.T) { lateAndRevised(t) })
}

const (
	fullDeployments, fullPackages, fullReleases = 300, 100, 3000
	fullAdvisories, fullRunning, fullDays       = 600, 30, 180
	fullRequires                                = 10 // of one release
)

// clock collects how long each kind of operation took.
type clock struct {
	t     testing.TB
	names []string
	took  map[string][]time.Duration
}

func (c *clock) time(name string, limit time.Duration, f func()) {
	start := time.Now()
	f()
	d := time.Since(start)
	c.add(name, d)
	if d > limit {
		c.t.Errorf("%s took %v, the limit is %v", name, d, limit)
	}
}

func (c *clock) add(name string, d time.Duration) {
	if c.took == nil {
		c.took = map[string][]time.Duration{}
	}
	if c.took[name] == nil {
		c.names = append(c.names, name)
	}
	c.took[name] = append(c.took[name], d)
}

func (c *clock) print() {
	for _, name := range c.names {
		all := c.took[name]
		slices.Sort(all)
		c.t.Logf("%-38s n=%-6d p50=%-12v p99=%-12v max=%v", name, len(all),
			all[len(all)/2], all[len(all)*99/100], all[len(all)-1])
	}
}

// planAndSplit times a plan request as a whole, and the core's share of it: all but the planner.
func (c *clock) planAndSplit(g *rig, day int) {
	plan, planning := g.s.plan, time.Duration(0)
	g.s.plan = func(in *rules.Input) []rules.Upgrade {
		start := time.Now()
		defer func() { planning = time.Since(start) }()
		return plan(in)
	}
	r := request(opsToken, "plans", "", fmt.Sprint("split", day), fmt.Sprintf(`{"day":%d,"slots":1000}`, day))
	start := time.Now()
	answer := g.s.Execute(r)
	total := time.Since(start)
	g.s.plan = plan
	g.want(answer, 201, "")
	c.add("POST /plans, 1,000 slots", total)
	c.add("  of that all but the planner", total-planning)
}

// partsOfAPlan times what a plan is made of, with the planner as it is when others wait and when
// nobody does. With few slots a search for sets meets their end over and over.
func (c *clock) partsOfAPlan(g *rig, day int64) {
	for _, slots := range []int{1000, 100, 40, 10} {
		var in *rules.Input
		name := func(part string) string { return fmt.Sprintf("%d slots: %s", slots, part) }
		c.time(name("input"), time.Second, func() { in = g.s.state.plannerInput(day, slots) })
		c.time(name("check that builds it all"), time.Second, func() { rules.Settle(in, nil) })
		for _, way := range []string{"quick", "full"} {
			in.Quick = way == "quick"
			c.time(name(way+" plan and check"), time.Second, func() { rules.Settle(in, g.s.plan(in)) })
		}
	}
}

func memory() string {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	return fmt.Sprintf("%d MB live, %d MB from the system", m.HeapAlloc>>20, m.Sys>>20)
}

func fullFleet() string {
	var teams, deployments []string
	for i := range 20 {
		teams = append(teams, fmt.Sprintf(`{"team_id":"t%02d","token":"team-%d"}`, i, i))
	}
	for i := range fullDeployments {
		deployments = append(deployments, fmt.Sprintf(
			`{"deployment_id":"d%03d","team_id":"t%02d","criticality":%d,"windows":[0,1,2,3,4,5,6]}`,
			i, i%20, 1+i%5))
	}
	return fmt.Sprintf(`{"teams":[%s],"deployments":[%s],"feed_token":"feed-token",
		"scanner_token":"scanner-token","ops_token":"ops-token"}`,
		strings.Join(teams, ","), strings.Join(deployments, ","))
}

// longName is a package name of the greatest length, different from the first character on.
func longName(i int) string { return fmt.Sprintf("%03d%s", i, strings.Repeat("-long-name", 6)) }

// longVersion is version n of a package, in the longest text there is and with all that differs
// at its end, so that comparing two takes longest. A scan writes the same version another way.
func longVersion(e version.Ecosystem, n int, scanned bool) string {
	text, other := "", ""
	switch e {
	case version.Plain:
		text = fmt.Sprintf("999999999.%d.%d", 900000000+n/50, 900000000+n%50)
		other = text
	case version.Wren:
		text = fmt.Sprintf("999999999.999999999.999999999-a-long-pre.%d", 900000000+n)
		other = text + "+" + strings.Repeat("s", 63-len(text))
		text += "+" + strings.Repeat("r", 63-len(text))
	case version.Heron:
		text = fmt.Sprintf("999999999.999999999.999999999.999999999.%d.post7", 900000000+n)
		other = "0!" + text
	case version.Crane:
		text = "9:" + strings.Repeat("1a", 25) + fmt.Sprintf("1.%d", 90000000+n)
		other = strings.Replace(text, "9:1a", "9:01a", 1)
	}
	if scanned {
		return other
	}
	return text
}

var ecosystems = []version.Ecosystem{version.Plain, version.Wren, version.Heron, version.Crane}

// releaseRequiringAll publishes a version of the package number p that requires 10 of the others
// in its ecosystem, which are the ones a multiple of step away.
func (g *rig) releaseRequiringAll(e version.Ecosystem, p, step, packages, day int, text string, low, high string) {
	requires := make([]string, fullRequires)
	for i := range requires {
		requires[i] = fmt.Sprintf(`{"package":%q,"range":{"introduced":%q,"fixed":%q}}`,
			longName((p+step*(i+1))%packages), low, high)
	}
	g.want(g.post(feedToken, "releases", "", fmt.Sprintf(
		`{"ecosystem":%q,"package":%q,"version":%q,"day":%d,"requires":[%s]}`,
		e, longName(p), text, day, strings.Join(requires, ","))), 201, "")
}

// readThePast times every kind of read of earlier days, alone and 50 at once.
func (c *clock) readThePast(g *rig, highest int64) {
	const alone = 100 * time.Millisecond
	c.t.Helper()
	reads := map[string]func(day int64) wire.Response{
		"summary as of a day": func(day int64) wire.Response { return g.s.Summary(opsToken, wire.Moment{AsOf: &day}, "") },
		"500 exposures as of a day": func(day int64) wire.Response {
			return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Moment: wire.Moment{AsOf: &day}})
		},
		"one ecosystem's as of a day": func(day int64) wire.Response {
			return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Moment: wire.Moment{AsOf: &day}, Ecosystem: version.Heron})
		},
		"a deployment as of a day": func(day int64) wire.Response { return g.s.Deployment(opsToken, "d123", &day, "") },
		"summary as known on a day": func(day int64) wire.Response {
			known := day + (highest-day)/2
			return g.s.Summary(opsToken, wire.Moment{AsOf: &day, Known: &known}, "")
		},
		"500 exposures as known on a day": func(day int64) wire.Response {
			known := min(highest, day+7)
			return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, Moment: wire.Moment{AsOf: &day, Known: &known}})
		},
		"500 exposures of now": func(int64) wire.Response { return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500}) },
	}
	for _, name := range slices.Sorted(maps.Keys(reads)) {
		for i := range int64(20) {
			c.time(name, alone, func() { g.want(reads[name](highest*i/19), 200, "") })
		}
		together(c, "  50 at once", func(i int) wire.Response { return reads[name](int64(i) * 7 % (highest + 1)) })
	}
}

// fullQuarter has every deployment scanned every day with 30 packages, 54,000 scans in all.
func fullQuarter(t *testing.T) {
	c := &clock{t: t}
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	g.reset(fullFleet())
	perPackage := fullReleases / fullPackages
	ecosystem := func(p int) version.Ecosystem { return ecosystems[p%len(ecosystems)] }
	text := func(p, r int) string { return longVersion(ecosystem(p), r, false) }

	released := 0
	for day := range fullDays {
		for ; released < fullReleases*(day+60)/(fullDays+59); released++ {
			p, r := released%fullPackages, released/fullPackages
			c.time("POST /releases", time.Second, func() {
				g.releaseRequiringAll(ecosystem(p), p, len(ecosystems), fullPackages, day, text(p, r), text(p, 0), text(p, r+2))
			})
			if day%20 == 0 {
				c.time("planner input after a release", time.Second, func() { g.s.state.plannerInput(int64(day), 1000) })
			}
		}
		newest := released/fullPackages - 1
		for i := fullAdvisories * day / fullDays; i < fullAdvisories*(day+1)/fullDays; i++ {
			p := i % fullPackages
			ranges := fmt.Sprintf(`{"introduced":null,"fixed":%q}`, text(p, min(newest+i%3, perPackage-1)))
			c.time("POST /advisories", time.Second, func() {
				g.adviseIn(string(ecosystem(p)), fmt.Sprintf("ADV-%04d", i), longName(p), ranges, i%101, day)
			})
		}
		for d := range fullDeployments {
			entries := make([]string, fullRunning)
			for k := range entries {
				p := (d + k*3) % fullPackages
				entries[k] = fmt.Sprintf("%s %s %s", ecosystem(p), longName(p),
					longVersion(ecosystem(p), max(0, newest-(d*k+day)%8), true))
			}
			r := request(scannerToken, "scans", fmt.Sprintf("d%03d", d), fmt.Sprintf("%08x-%d-%d", d*day*2654435761, day, d),
				scanBody(day, entries...))
			c.time("POST scans", time.Second, func() {
				if a := g.s.Execute(r); a.Status != 200 {
					t.Fatalf("%s", a.Body)
				}
			})
		}
		c.time("POST /plans, 1,000 slots", time.Second, func() { g.planned(fmt.Sprintf(`{"day":%d,"slots":1000}`, day)) })
		c.time("GET /exposures, 500 rows", time.Second, func() { g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500}) })
		c.time("GET /summary", time.Second, func() { g.s.Summary(opsToken, wire.Moment{}, "") })
	}
	summary := g.s.Summary(opsToken, wire.Moment{}, "")
	t.Logf("state: %s; memory: %s", summary.Body, memory())
	c.readThePast(g, fullDays-1)

	var doc []byte
	c.time("export", time.Second, func() { doc, _ = g.s.Export() })
	file, _ := os.Stat(g.dir + "/journal")
	t.Logf("journal %d MB, document %d MB", file.Size()>>20, len(doc)>>20)
	c.time("import", 10*time.Second, func() {
		if err := g.s.Import(doc); err != nil {
			t.Fatal(err)
		}
	})
	c.time("export after import", time.Second, func() { g.s.Export() })
	g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, string(summary.Body))
	t.Logf("memory after import: %s", memory())
	c.time("restart after import", 10*time.Second, g.restart)
	g.s.Close()

	g.open()
	c.time("reset", 10*time.Second, func() { g.reset(fullFleet()) })
	c.print()
	restartRaw(t, doc, string(summary.Body))
}

// restartRaw measures a start from a journal that was written record by record, as a running
// service leaves it.
func restartRaw(t *testing.T, doc []byte, summary string) {
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	if err := g.s.Import(doc); err != nil {
		t.Fatal(err)
	}
	blocks := g.s.journal.Blocks()()
	g.s.Close()
	g.dir = t.TempDir()
	g.open()
	for _, b := range blocks {
		if err := b.Records(func(r []byte) error { _, err := g.s.journal.Append(r); return err }); err != nil {
			t.Fatal(err)
		}
	}
	g.s.Close()
	blocks, g.s = nil, nil
	runtime.GC()
	start := time.Now()
	g.open()
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("a start took %v", d)
	} else {
		t.Logf("start from the raw journal: %v; memory: %s", d, memory())
	}
	g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, summary)
	g.s.Close()
}

// onePackageRig builds the state of onePackageForAll.
func onePackageRig(t testing.TB, c *clock, e version.Ecosystem) *rig {
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	g.reset(fullFleet())
	text := func(n int) string { return longVersion(e, n, false) }
	for i := range fullReleases {
		c.time("POST /releases", time.Second, func() { g.releaseIn(string(e), "libz", 0, text((i*1009)%fullReleases)) })
	}
	for d := range fullDeployments {
		g.scanAll(fmt.Sprintf("d%03d", d), 0, fmt.Sprintf("%s libz %s", e, text(d%20)))
	}
	for i := range fullAdvisories {
		ranges := []string{fmt.Sprintf(`{"introduced":null,"fixed":%q}`, text(30+i*4))}
		for k := range 9 {
			ranges = append(ranges, fmt.Sprintf(`{"introduced":%q,"fixed":%q}`, text(2450+k*60+i%20), text(2480+k*60+i%25)))
		}
		c.time("POST /advisories", time.Second, func() {
			g.adviseIn(string(e), fmt.Sprintf("ADV-%04d", i), "libz", strings.Join(ranges, ","), i%101, 0)
		})
	}
	return g
}

// BenchmarkPlannerInput builds the planner's input at its largest, 180,000 open exposures.
func BenchmarkPlannerInput(b *testing.B) {
	g := onePackageRig(b, &clock{t: b}, version.Crane)
	defer g.s.Close()
	for _, changed := range []bool{false, true} {
		b.Run(fmt.Sprintf("changed=%v", changed), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if changed {
					g.s.state.packages[0].forPlanner, g.s.state.planFleet = nil, nil
				}
				g.s.state.plannerInput(1, 1000)
			}
		})
	}
}

// onePackageForAll is the worst input of a plan: all releases and advisories belong to one
// package that every deployment runs, with 10 ranges each, so 180,000 exposures are open.
func onePackageForAll(t *testing.T, e version.Ecosystem) {
	c := &clock{t: t}
	g := onePackageRig(t, c, e)
	t.Logf("state: %s; memory: %s", g.s.Summary(opsToken, wire.Moment{}, "").Body, memory())

	for day := range 20 {
		c.time("input, package changed", time.Second, func() {
			g.s.state.packages[0].forPlanner, g.s.state.planFleet = nil, nil
			g.s.state.plannerInput(int64(day), 1000)
		})
		c.partsOfAPlan(g, int64(day))
		c.planAndSplit(g, day)
		c.time("GET /summary", time.Second, func() { g.s.Summary(opsToken, wire.Moment{}, "") })
		c.time("GET /exposures, 500 rows", time.Second, func() { g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500}) })
		c.time("POST scans, 600 exposures", time.Second, func() { g.scanAll("d007", day, fmt.Sprintf("%s libz %s", e, longVersion(e, day%20, true))) })
	}

	burstOfPlans(c, g, 100)
	together(c, "50 summaries at once", func(int) wire.Response { return g.s.Summary(opsToken, wire.Moment{}, "") })
	together(c, "50 exposure pages at once", func(i int) wire.Response {
		return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, AfterDeployment: fmt.Sprintf("d%03d", i%300), AfterAdvisory: "A"})
	})
	c.print()
	g.s.Close()
}

// together makes 50 calls at once, five times, or until that takes far too long.
func together(c *clock, name string, call func(i int) wire.Response) {
	for round := range 5 {
		var all sync.WaitGroup
		start := time.Now()
		c.time(name, time.Second, func() {
			for i := range 50 {
				all.Add(1)
				go func() {
					defer all.Done()
					if r := call(round*50 + i); r.Status != 200 && r.Status != 201 && r.Status != 409 {
						c.t.Errorf("%s: %s", name, r.Body)
					}
				}()
			}
			all.Wait()
		})
		if time.Since(start) > 10*time.Second {
			return
		}
	}
}

// burstOfPlans asks for 50 plans at once. Their days, the ones after day, rise in the order the
// requests are decided in, so that none is refused as stale. When each has other slots, no plan
// is like an earlier one.
func burstOfPlans(c *clock, g *rig, day int) {
	for _, slots := range []struct {
		name string
		of   func(i int) int
	}{
		{"1,000 slots", func(int) int { return 1000 }},
		{"951 to 1,000 slots", func(i int) int { return 951 + i }},
		{"101 to 150 slots", func(i int) int { return 101 + i }},
		{"1 to 50 slots", func(i int) int { return 1 + i }},
	} {
		var next sync.Mutex
		n := 0
		together(c, "50 plans at once, "+slots.name, func(int) wire.Response {
			next.Lock()
			defer next.Unlock()
			day++
			n++
			r := request(opsToken, "plans", "", fmt.Sprint("plan", day), fmt.Sprintf(`{"day":%d,"slots":%d}`, day, slots.of(n%50)))
			g.s.plansWaiting.Add(1) // as if all 50 stood at the service's own lock
			defer g.s.plansWaiting.Add(-1)
			return g.s.Execute(r)
		})
	}
}

// Which version of package p deployment d runs at first, from 20 to 49.
func inGroups(d, p int) int     { return 20 + (d*7+p*11)%30 }
func allDifferent(d, p int) int { return 20 + (d*(p+1)+d/30*(p%7)+p*11)%30 }

// samePackagesRig builds the state of samePackagesForAll.
func samePackagesRig(t testing.TB, runs func(d, p int) int) *rig {
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	g.reset(fullFleet())
	two := []version.Ecosystem{version.Wren, version.Crane} // so that each has 10 others to require
	ecosystem := func(p int) version.Ecosystem { return two[p%len(two)] }
	const perPackage = fullReleases / fullRunning
	for p := range fullRunning {
		e := ecosystem(p)
		for n := range perPackage {
			g.releaseRequiringAll(e, p, len(two), fullRunning, 0, longVersion(e, n, false),
				longVersion(e, n/2, false), longVersion(e, n+50, false))
		}
	}
	for d := range fullDeployments {
		g.scanSamePackages(d, 0, runs)
	}
	for i := range fullAdvisories {
		p := i % fullRunning
		g.adviseIn(string(ecosystem(p)), fmt.Sprintf("ADV-%04d", i), longName(p),
			fmt.Sprintf(`{"introduced":null,"fixed":%q}`, longVersion(ecosystem(p), 50+(i*13)%50, false)), i%101, 0)
	}
	return g
}

// scanSamePackages reports a version of each of the 30 packages of samePackagesRig.
func (g *rig) scanSamePackages(d, day int, runs func(d, p int) int) {
	entries := make([]string, fullRunning)
	for p := range entries {
		e := []version.Ecosystem{version.Wren, version.Crane}[p%2]
		entries[p] = fmt.Sprintf("%s %s %s", e, longName(p), longVersion(e, runs(d, p), true))
	}
	g.scanAll(fmt.Sprintf("d%03d", d), day, entries...)
}

// scansChangeEverything has 54,000 scans that each move most packages, so that hundreds of
// exposures open and close with each. It is the longest import.
func scansChangeEverything(t *testing.T) {
	c := &clock{t: t}
	g := samePackagesRig(t, inGroups)
	defer func() { g.s.Close() }()
	for day := 1; day <= fullDays; day++ {
		for d := range fullDeployments {
			c.time("POST scans", time.Second, func() {
				g.scanSamePackages(d, day, func(d, p int) int { return (inGroups(d, p) + day*(p%7)) % 100 })
			})
		}
	}
	summary := g.s.Summary(opsToken, wire.Moment{}, "")
	t.Logf("state: %s; memory: %s", summary.Body, memory())
	c.readThePast(g, fullDays)
	doc, err := g.s.Export()
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		c.time("import", 10*time.Second, func() { g.importDocument(doc) })
	}
	c.time("restart", 20*time.Second, g.restart)
	g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, string(summary.Body))
	t.Logf("memory after a restart: %s", memory())
	c.print()
}

// samePackagesForAll gives the longest plans: every deployment runs the same 30 packages, so one
// slot serves many deployments, and 1,000 slots can move nearly everything that runs.
func samePackagesForAll(t *testing.T, runs func(d, p int) int) {
	c := &clock{t: t}
	g := samePackagesRig(t, runs)
	defer func() { g.s.Close() }()
	t.Logf("state: %s; memory: %s", g.s.Summary(opsToken, wire.Moment{}, "").Body, memory())
	for day := 1; day <= 10; day++ {
		c.partsOfAPlan(g, int64(day))
		c.planAndSplit(g, day)
	}
	burstOfPlans(c, g, 100)
	t.Logf("memory: %s", memory())
	c.print()
}

// savedState plans on a state that was exported to a file.
func savedState(t *testing.T, path string) {
	doc, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: t}
	g := newRig(t)
	c.time("import", 10*time.Second, func() { g.importDocument(doc) })
	day := int(g.s.state.day)
	for ahead := 1; ahead <= 7; ahead++ {
		c.partsOfAPlan(g, int64(day+ahead))
	}
	c.planAndSplit(g, day+1)
	burstOfPlans(c, g, day+10)
	c.print()
}

// comeAndGo is the longest past: each of the 54,000 scans closes and opens half of the 600
// exposures that a deployment can have.
func comeAndGo(t *testing.T) {
	c := &clock{t: t}
	g := comeAndGoRig(t)
	defer func() { g.s.Close() }()
	for day := range fullDays {
		for d := range fullDeployments {
			c.time("POST scans", time.Second, func() { g.scanComeAndGo(d, day) })
		}
	}
	c.measureThePast(g, fullDays-1)
}

// comeAndGoRig has one package and 600 advisories on it, half of them for one version and half
// for another.
func comeAndGoRig(t testing.TB) *rig {
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	g.reset(fullFleet())
	g.releaseIn("heron", longName(0), 0, "1", "2", "3")
	for i := range fullAdvisories {
		ranges := `{"introduced":null,"fixed":"2"}`
		if i%2 == 1 {
			ranges = `{"introduced":"2","fixed":"3"}`
		}
		g.adviseIn("heron", fmt.Sprintf("ADV-%04d", i), longName(0), ranges, i%101, 0)
	}
	return g
}

// scanComeAndGo reports the one version on even days and the other on odd ones.
func (g *rig) scanComeAndGo(d, day int) {
	g.scanAll(fmt.Sprintf("d%03d", d), day, fmt.Sprintf("heron %s 0!%d.0.0.0.0", longName(0), 1+day%2))
}

// measureThePast times reads, an import and a start, and checks that these keep the state.
func (c *clock) measureThePast(g *rig, highest int64) {
	c.t.Helper()
	summary := g.s.Summary(opsToken, wire.Moment{}, "")
	c.t.Logf("state: %s; memory: %s", summary.Body, memory())
	c.readThePast(g, highest)
	doc, err := g.s.Export()
	if err != nil {
		c.t.Fatal(err)
	}
	c.time("import", 10*time.Second, func() { g.importDocument(doc) })
	c.time("restart", 20*time.Second, g.restart)
	g.body(g.s.Summary(opsToken, wire.Moment{}, ""), 200, string(summary.Body))
	c.t.Logf("memory after a restart: %s", memory())
	c.print()
}
