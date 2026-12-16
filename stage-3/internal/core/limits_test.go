package core

import (
	"fmt"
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
func TestLimits(t *testing.T) {
	if os.Getenv("EXPOSURE_LIMITS") == "" {
		t.Skip("set EXPOSURE_LIMITS=1 to measure")
	}
	t.Run("full quarter", func(t *testing.T) { fullQuarter(t) })
	for _, e := range []version.Ecosystem{version.Plain, version.Crane} {
		t.Run("one package for all, "+string(e), func(t *testing.T) { onePackageForAll(t, e) })
	}
	t.Run("same packages for all", func(t *testing.T) { samePackagesForAll(t) })
}

const (
	fullDeployments, fullPackages, fullReleases = 300, 100, 3000
	fullAdvisories, fullRunning, fullDays       = 600, 30, 180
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
		c.t.Logf("%-34s n=%-6d p50=%-12v p99=%-12v max=%v", name, len(all),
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
			c.time("POST /releases", time.Second, func() { g.releaseIn(string(ecosystem(p)), longName(p), day, text(p, r)) })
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
		c.time("GET /summary", time.Second, func() { g.s.Summary(opsToken, nil, "") })
	}
	summary := g.s.Summary(opsToken, nil, "")
	t.Logf("state: %s; memory: %s", summary.Body, memory())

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
	g.body(g.s.Summary(opsToken, nil, ""), 200, string(summary.Body))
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
	g.body(g.s.Summary(opsToken, nil, ""), 200, summary)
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
					g.s.state.packages[0].forPlanner = nil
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
	t.Logf("state: %s; memory: %s", g.s.Summary(opsToken, nil, "").Body, memory())

	for day := range 20 {
		c.time("input, package changed", time.Second, func() {
			g.s.state.packages[0].forPlanner = nil
			g.s.state.plannerInput(int64(day), 1000)
		})
		var in *rules.Input
		c.time("input", time.Second, func() { in = g.s.state.plannerInput(int64(day), 1000) })
		lawful := g.s.plan(in)
		c.time("check that finds nothing to repair", time.Second, func() { rules.Settle(in, lawful) })
		c.time("check that builds the whole plan", time.Second, func() { rules.Settle(in, nil) })
		in.Quick = true
		c.time("planner, quick", time.Second, func() { g.s.plan(in) })
		in.Quick = false
		c.time("planner, full", time.Second, func() { g.s.plan(in) })
		c.planAndSplit(g, day)
		c.time("GET /summary", time.Second, func() { g.s.Summary(opsToken, nil, "") })
		c.time("GET /exposures, 500 rows", time.Second, func() { g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500}) })
		c.time("POST scans, 600 exposures", time.Second, func() { g.scanAll("d007", day, fmt.Sprintf("%s libz %s", e, longVersion(e, day%20, true))) })
	}

	burstOfPlans(c, g, 100)
	together(c, "50 summaries at once", func(int) wire.Response { return g.s.Summary(opsToken, nil, "") })
	together(c, "50 exposure pages at once", func(i int) wire.Response {
		return g.s.Exposures(opsToken, wire.ExposureQuery{Limit: 500, AfterDeployment: fmt.Sprintf("d%03d", i%300), AfterAdvisory: "A"})
	})
	c.print()
	g.s.Close()
}

// together makes 50 calls at once, five times.
func together(c *clock, name string, call func(i int) wire.Response) {
	for round := range 5 {
		var all sync.WaitGroup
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
	}
}

// burstOfPlans asks for 50 plans at once. Their days, the ones after day, rise in the order the
// requests are decided in, so that none is refused as stale.
func burstOfPlans(c *clock, g *rig, day int) {
	var next sync.Mutex
	together(c, "50 plans at once, all carried out", func(int) wire.Response {
		next.Lock()
		defer next.Unlock()
		day++
		r := request(opsToken, "plans", "", fmt.Sprint("plan", day), fmt.Sprintf(`{"day":%d,"slots":1000}`, day))
		g.s.plansWaiting.Add(1) // as if all 50 stood at the service's own lock
		defer g.s.plansWaiting.Add(-1)
		return g.s.Execute(r)
	})
}

// samePackagesForAll gives the longest plans: every deployment runs the same 30 packages, so one
// slot serves many deployments, and 1,000 slots can move nearly everything that runs.
func samePackagesForAll(t *testing.T) {
	c := &clock{t: t}
	g := &rig{t: t, dir: t.TempDir()}
	g.open()
	defer func() { g.s.Close() }()
	g.reset(fullFleet())
	ecosystem := func(p int) version.Ecosystem { return ecosystems[p%len(ecosystems)] }
	const perPackage = fullReleases / fullRunning
	for p := range fullRunning {
		for n := range perPackage {
			g.releaseIn(string(ecosystem(p)), longName(p), 0, longVersion(ecosystem(p), n, false))
		}
	}
	for d := range fullDeployments {
		entries := make([]string, fullRunning)
		for p := range entries {
			entries[p] = fmt.Sprintf("%s %s %s", ecosystem(p), longName(p),
				longVersion(ecosystem(p), 20+(d*7+p*11)%30, true))
		}
		g.scanAll(fmt.Sprintf("d%03d", d), 0, entries...)
	}
	for i := range fullAdvisories {
		p := i % fullRunning
		g.adviseIn(string(ecosystem(p)), fmt.Sprintf("ADV-%04d", i), longName(p),
			fmt.Sprintf(`{"introduced":null,"fixed":%q}`, longVersion(ecosystem(p), 50+(i*13)%50, false)), i%101, 0)
	}
	t.Logf("state: %s; memory: %s", g.s.Summary(opsToken, nil, "").Body, memory())
	for day := 1; day <= 10; day++ {
		c.planAndSplit(g, day)
	}
	burstOfPlans(c, g, 100)
	t.Logf("memory: %s", memory())
	c.print()
}
