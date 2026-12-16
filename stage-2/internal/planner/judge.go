package planner

// The work of judging is fixed by design. Following one course through one scenario costs one
// unit; drawing a scenario of one package, or playing one for a pair, costs the others.
const (
	drawUnits       = 12
	pairUnits       = 0.1
	mostScenarios   = 160
	fewestScenarios = 4
)

const workUnits = 20000

// judged is what a package's pairs gain from an upgrade today.
type judged struct {
	targets []int // the releases considered, oldest first
	pairs   []pair
}

// judgeAll values every upgrade that a plan may hold today: the loss it avoids compared with
// leaving the pair for a later day, as the mean over scenarios of its package's future.
func judgeAll(in *Input, o *outlook, newest [][]int) []judged {
	packages := listPairs(in, newest)
	prices := o.learnPrices(in)
	courses := make([][]*course, len(packages))
	units := 1.0
	for p := range packages {
		if pairs := packages[p].pairs; len(pairs) > 0 {
			courses[p] = shareCourses(in, prices, p, pairs)
			units += drawUnits + float64(len(courses[p])) + pairUnits*float64(len(pairs))
		}
	}
	scenarios := min(max(int(workUnits/units), fewestScenarios), mostScenarios)
	for p := range packages {
		if len(packages[p].pairs) == 0 {
			continue
		}
		f := o.newFuture(in, p, scenarios)
		packages[p].targets = f.targets
		for _, c := range courses[p] {
			c.follow(f)
		}
		for i := range packages[p].pairs {
			packages[p].pairs[i].judge(in, o, f)
		}
	}
	return packages
}

// listPairs returns, by package, the pairs that a plan may upgrade today.
func listPairs(in *Input, newest [][]int) []judged {
	latest, users := make([]int, len(in.Packages)), make([]int, len(in.Packages))
	for p := range latest {
		latest[p] = newestRelease(in.Packages[p].Releases)
	}
	each := func(do func(d int, days uint64, running *Running)) {
		for d := range in.Deployments {
			deployment := &in.Deployments[d]
			if !deployment.openOn(in.Day) {
				continue
			}
			days := openDays(deployment, in.Day)
			for r := range deployment.Running {
				if running := &deployment.Running[r]; running.Release < latest[running.Package] {
					do(d, days, running)
				}
			}
		}
	}
	each(func(_ int, _ uint64, running *Running) { users[running.Package]++ })
	packages := make([]judged, len(in.Packages))
	for p := range packages {
		packages[p].pairs = make([]pair, 0, users[p])
	}
	each(func(d int, days uint64, running *Running) {
		p := running.Package
		packages[p].pairs = append(packages[p].pairs, pair{deployment: d, days: days,
			running: running, closes: closable(running, newest[p])})
	})
	return packages
}

// newestRelease is the newest release that a plan may move to, or -1.
func newestRelease(releases []Release) int {
	i := len(releases) - 1
	for i >= 0 && releases[i].Yanked {
		i--
	}
	return i
}

// shareCourses gives every pair of package p its course: the same one to pairs that can be
// upgraded on the same days at the same price.
func shareCourses(in *Input, prices *slotPrices, p int, pairs []pair) []*course {
	type key struct {
		days        uint64
		criticality int
	}
	var courses []*course
	known := map[key]*course{}
	for i := range pairs {
		k := key{days: pairs[i].days}
		if !in.Packages[p].Shared { // the price of a shared slot is the same for all
			k.criticality = in.Deployments[pairs[i].deployment].Criticality
		}
		c := known[k]
		if c == nil {
			c = &course{days: k.days, price: prices.upgrade(in, p, k.criticality)}
			known[k] = c
			courses = append(courses, c)
		}
		pairs[i].course = c
	}
	return courses
}
