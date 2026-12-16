package planner

import "slices"

// random is a small fixed generator (splitmix64): plans must be the same for the same input,
// whatever the version of the standard library.
type random uint64

func (r *random) next() float64 {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return float64((z^z>>31)>>11) / (1 << 53)
}

func (r *random) pick(n int) int { return int(r.next() * float64(n)) }

const (
	newestTargets = 2 // how many of the newest releases are considered as targets
	mostReleases  = 8 // releases followed per scenario
	// mostArrivals bounds the advisories a scenario expects a day; when more are expected, fewer
	// but heavier ones stand for them.
	mostArrivals = 0.5
)

// arrival is an advisory that a scenario publishes on a later day.
type arrival struct {
	day     int // days from today
	pattern *pattern
	before  int       // releases of the scenario published before it
	weight  []float32 // weight on each day, for criticality 1
}

// scenario is one possible future of a package: which releases and advisories come. Versions
// are numbered from 0: first the future's targets, then the scenario's own releases.
type scenario struct {
	released []int     // day each version is released, from today
	cost     []float32 // cost[day*len(released)+version], for criticality 1
	arrivals []arrival
}

// future holds the scenarios of one package. Every pair that runs the package is judged on the
// same scenarios, so that chance does not decide between them.
type future struct {
	targets   []int // the releases a plan may move to
	scenarios []scenario
	curves    [][]float32         // curves[a][day]: expected weight of advisory a, not overdue
	hits      [maxStale][]float32 // per staleness: cost of arrivals, by scenario and day
}

// curve is the expected weight of a known advisory on each of the next days, for criticality 1,
// before it is overdue.
func (o *outlook) curve(a *Advisory, today int64) []float32 {
	c := make([]float32, lookahead)
	chance := o.stillToCome(float64(a.Likelihood), float64(today-a.Published))
	for s := range c {
		w := float64(a.Severity)
		if a.Exploited >= 0 {
			w *= exploitedFactor
		} else {
			w *= o.expectedFactor(chance, s)
		}
		c[s] = float32(w)
	}
	return c
}

// newFuture draws the package's scenarios.
func (o *outlook) newFuture(in *Input, p, scenarios int) *future {
	pkg := &in.Packages[p]
	f := &future{curves: make([][]float32, len(pkg.Advisories))}
	last := len(pkg.Releases) - 1
	for t := last; t >= 0 && len(f.targets) < newestTargets; t-- {
		if !pkg.Releases[t].Yanked {
			f.targets = append(f.targets, t)
		}
	}
	slices.Reverse(f.targets)
	known := make([]float32, lookahead*len(f.targets))
	waiting := -1 // days since the last advisory that no release fixes yet
	for a := range pkg.Advisories {
		for i, t := range f.targets {
			if !pkg.Advisories[a].Inside[t] {
				continue
			}
			for s, w := range f.curve(o, in, pkg, a) {
				known[s*len(f.targets)+i] += w
			}
			if t == last {
				waiting = int(in.Day - pkg.Advisories[a].Published)
			}
		}
	}
	r := random(p)
	for i := 0; i < scenarios; i++ {
		f.scenarios = append(f.scenarios, o.draw(&r, p, len(f.targets), known, waiting))
	}
	return f
}

// curve returns the advisory's curve, computed once.
func (f *future) curve(o *outlook, in *Input, pkg *Package, a int) []float32 {
	if f.curves[a] == nil {
		f.curves[a] = o.curve(&pkg.Advisories[a], in.Day)
	}
	return f.curves[a]
}

// draw plays one possible future of package p. Advisories and releases come at the package's
// rates. An advisory that covers the newest release is fixed by a release of its own after a
// delay seen before; until then the package releases nothing else.
func (o *outlook) draw(r *random, p, targets int, known []float32, waiting int) scenario {
	sc := scenario{released: make([]int, targets, targets+mostReleases)}
	advisoryRate, heavier := o.advisoryRate[p], 1.0
	if advisoryRate > mostArrivals {
		advisoryRate, heavier = mostArrivals, advisoryRate/mostArrivals
	}
	fix := -1
	if waiting >= 0 {
		fix = max(1, o.fixDelays[r.pick(len(o.fixDelays))]-waiting)
	}
	for s := 1; s < lookahead; s++ {
		comes := r.next() < o.releaseRate[p]
		if (s == fix || comes && fix < 0) && len(sc.released) < targets+mostReleases {
			sc.released = append(sc.released, s)
		}
		if s == fix {
			fix = -1
		}
		if r.next() >= advisoryRate {
			continue
		}
		like := &o.patterns[r.pick(len(o.patterns))]
		if like.covers[0] && fix < 0 {
			fix = s + o.fixDelays[r.pick(len(o.fixDelays))]
		}
		sc.arrivals = append(sc.arrivals, arrival{day: s, pattern: like,
			before: len(sc.released), weight: o.arrivalWeight(like, s, heavier)})
	}
	versions := len(sc.released)
	sc.cost = make([]float32, lookahead*versions)
	for s := 0; s < lookahead; s++ {
		copy(sc.cost[s*versions:], known[s*targets:(s+1)*targets])
	}
	for _, a := range sc.arrivals {
		for v := 0; v < a.before; v++ {
			if !a.pattern.covers[min(a.before-1-v, maxStale-1)] {
				continue
			}
			for s := a.day; s < lookahead; s++ {
				sc.cost[s*versions+v] += a.weight[s]
			}
		}
	}
	return sc
}

// arrivalWeight is the expected weight on each day of an advisory published on day from.
func (o *outlook) arrivalWeight(p *pattern, from int, heavier float64) []float32 {
	weight := make([]float32, lookahead)
	due := from + int(daysToFix(int(p.severity)))
	for s := from; s < lookahead; s++ {
		w := heavier * p.severity * o.expectedFactor(p.likelihood/1000, s-from)
		if s > due {
			w *= overdueFactor
		}
		weight[s] = float32(w)
	}
	return weight
}

// arrivalsOn returns what the scenarios' advisories cost a deployment that keeps running the
// given release, by scenario and day.
func (f *future) arrivalsOn(release, releases int) []float32 {
	stale := min(releases-1-release, maxStale-1) // older versions all fare the same
	if f.hits[stale] != nil {
		return f.hits[stale]
	}
	cost := make([]float32, len(f.scenarios)*lookahead)
	for i := range f.scenarios {
		row := cost[i*lookahead : (i+1)*lookahead]
		for _, a := range f.scenarios[i].arrivals {
			if a.pattern.covers[min(stale+a.before-len(f.targets), maxStale-1)] {
				for s := a.day; s < lookahead; s++ {
					row[s] += a.weight[s]
				}
			}
		}
	}
	f.hits[stale] = cost
	return cost
}
