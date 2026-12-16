package planner

// The work of judging is fixed by design. Following one course through one scenario costs one
// unit; drawing a scenario of one package, or playing one for a pair, costs the others.
const (
	drawUnits       = 12
	pairUnits       = 0.1
	mostScenarios   = 160
	fewestScenarios = 4
)

// firstShare is the part of the scenarios that the first values rest on.
const firstShare = 0.25

const workUnits = 20000

// judged is what the pairs of one package gain from an upgrade today.
type judged struct {
	pairs   []pair
	courses []*course // of the pairs, each once
	future  *future   // nil without pairs
}

// judgeAll values every upgrade that a plan may hold today: the loss it avoids compared with
// leaving the pair for a later day, as the mean over scenarios of its package's future.
//
// It does so twice. The first values, from a part of the scenarios, show what today's last slot
// is worth, and with that the prices of the next slots are corrected.
func judgeAll(in *Input, o *outlook, newest [][]int) []judged {
	packages := listPairs(in, newest)
	chances := learnChances(in)
	for p := range packages {
		for i := range packages[p].pairs {
			j := &packages[p].pairs[i]
			j.chance = chances.of(in, j.deployment, p)
		}
	}
	prices := o.learnPrices(in, newest)
	units := 1.0
	for p := range packages {
		if j := &packages[p]; len(j.pairs) > 0 {
			j.courses = shareCourses(in, p, j.pairs)
			units += drawUnits + (1+firstShare)*(float64(len(j.courses))+pairUnits*float64(len(j.pairs)))
		}
	}
	scenarios := min(max(int(workUnits/units), fewestScenarios), mostScenarios)
	for p := range packages {
		if len(packages[p].pairs) > 0 {
			packages[p].future = o.newFuture(in, p, scenarios)
			for i := range packages[p].pairs {
				packages[p].pairs[i].prepare(in.Day, o, packages[p].future, &in.Packages[p])
			}
		}
	}
	meetRequirements(in, o, packages)
	for p := range packages {
		packages[p].judge(in, prices, p, max(1, int(firstShare*float64(scenarios))))
	}
	prices.correct(spend(in, packages).last)
	for p := range packages {
		packages[p].judge(in, prices, p, scenarios)
	}
	return packages
}

// judge values the pairs of package p at the given prices, on its first scenarios.
func (j *judged) judge(in *Input, prices *slotPrices, p, scenarios int) {
	for _, c := range j.courses {
		c.price = prices.upgrade(in, p, c.criticality)
		c.follow(j.future, scenarios)
	}
	for i := range j.pairs {
		j.pairs[i].judge(j.future, scenarios, in.Deployments[j.pairs[i].deployment].Criticality)
	}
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
			if !deployment.OpenOn(in.Day) {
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
func shareCourses(in *Input, p int, pairs []pair) []*course {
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
			c = &course{days: k.days, criticality: k.criticality}
			known[k] = c
			courses = append(courses, c)
		}
		pairs[i].course = c
	}
	return courses
}
