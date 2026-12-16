package planner

import (
	"math"
	"slices"
)

// fixWait is about how many days an overdue exposure stays open that an upgrade does not close.
const fixWait = 7

var dailyDiscount = float32(math.Exp(-1.0 / meanRemaining))

// pair is a package on a deployment that a plan may upgrade today.
type pair struct {
	deployment int
	running    *Running
	closes     bool   // some release closes one of its exposures
	days       uint64 // bit s: the deployment may be upgraded s days from today
	course     *course
	own        [lookahead]float32     // cost of its open exposures by day while it is left alone
	late       [newestTargets]float64 // see stillLate
	chance     float64                // that an upgrade planned today does anything (chance.go)
	heldBack   int                    // packages that require it and do not accept its newest release
	freed      [newestTargets]float64 // later upgrades that moving to each target no longer holds back
	value      [newestTargets]float64 // loss avoided by moving to each target today
}

// course is what lies ahead of a deployment once it runs one of a scenario's versions: the
// cheapest upgrades on its later days. Costs are for criticality 1, so every pair of a package
// that can be upgraded on the same days at the same price shares it.
type course struct {
	days        uint64
	price       [lookahead]float32     // of an upgrade, by day from today
	criticality int                    // 0 when the package is shared: it does not change the price
	cheapest    []float32              // by scenario and day: what upgrading on that day costs in all
	moved       [newestTargets]float64 // what moving to each target today costs, over the scenarios
}

// openDays returns the days on which the deployment may be upgraded: bit 0 is today.
func openDays(d *Deployment, today int64) (days uint64) {
	for s := 0; s < lookahead; s++ {
		if d.OpenOn(today + int64(s)) {
			days |= 1 << s
		}
	}
	return days
}

// follow works the course out for every scenario: from the last day back, it keeps for every
// version what running it costs from then on when each upgrade is made where it saves most.
func (c *course) follow(f *future, scenarios int) {
	c.cheapest = slices.Grow(c.cheapest[:0], scenarios*lookahead)[:scenarios*lookahead]
	c.moved = [newestTargets]float64{}
	for i := range f.scenarios[:scenarios] {
		sc, cheapest := &f.scenarios[i], c.cheapest[i*lookahead:][:lookahead]
		versions := len(sc.released)
		var cost [newestTargets + mostReleases]float32 // from the next day on, per version
		out := versions                                // those released by day s: they are in order of release
		for s := lookahead - 1; s > 0; s-- {
			for sc.released[out-1] > s {
				out--
			}
			today, ahead := sc.cost[s*versions:][:out], cost[:out]
			if c.days>>s&1 == 0 {
				for v := range today {
					ahead[v] = today[v] + dailyDiscount*ahead[v]
				}
				continue
			}
			best := float32(math.MaxFloat32) // upgrading to a version newer than v
			for v := out - 1; v >= 0; v-- {
				stay := today[v] + dailyDiscount*ahead[v]
				ahead[v] = min(stay, best)
				best = min(best, stay+c.price[s])
			}
			cheapest[s] = best
		}
		for t := range f.targets {
			c.moved[t] += float64(sc.cost[t] + dailyDiscount*cost[t])
		}
	}
}

// prepare works out what does not change with the scenarios.
func (p *pair) prepare(today int64, o *outlook, f *future, pkg *Package) {
	p.own = ownCost(today, o, f, p.running)
	for t, target := range f.targets {
		if target > p.running.Release {
			p.late[t] = stillLate(today, o, f, pkg, p.running, target)
		}
	}
}

// judge sets the pair's values: what it costs to leave it as it is today, less what it costs to
// move it to each target, both with the cheapest way on afterwards.
func (p *pair) judge(f *future, scenarios, criticality int) {
	arrivals := f.arrivalsOn(p.running.Release)
	companions := company * float32(p.heldBack)
	left := 0.0
	for i := range f.scenarios[:scenarios] {
		arrive, cheapest := arrivals[i*lookahead:][:lookahead], p.course.cheapest[i*lookahead:][:lookahead]
		leave := float32(0)
		for s := lookahead - 1; s > 0; s-- {
			leave = p.own[s] + arrive[s] + dailyDiscount*leave
			if p.days>>s&1 == 1 {
				leave = min(leave, cheapest[s]+companions*p.course.price[s])
			}
		}
		left += float64(p.own[0] + dailyDiscount*leave)
	}
	for t, target := range f.targets {
		if target > p.running.Release {
			avoided := (left-p.course.moved[t])/float64(scenarios) - p.late[t] +
				company*p.freed[t]*float64(p.course.price[later])
			p.value[t] = avoided * float64(criticality) * p.chance
		}
	}
}

// stillLate is what the exposures that moving to the target does not close cost more than its
// course says, for criticality 1: the course takes them as new, though they may be overdue, or
// accepted and cost nothing for now.
func stillLate(today int64, o *outlook, f *future, pkg *Package, running *Running, target int) float64 {
	sum := 0.0
	for _, open := range running.Open {
		if !pkg.Advisories[open.Advisory].Inside[target] {
			continue
		}
		g, back := f.known[open.Advisory], acceptedDays(&open, today)
		for s := range min(back, fixWait) {
			sum -= g.steady + g.rising*o.soon[s]
		}
		for s := max(open.FixBy-today+1, int64(back)); s < fixWait; s++ {
			sum += (overdueFactor - 1) * (g.steady + g.rising*o.soon[s])
		}
	}
	return sum
}

// acceptedDays is for how many days from today an exposure costs nothing because its risk is
// accepted, within the days looked ahead.
func acceptedDays(open *Open, today int64) int {
	return int(min(max(open.AcceptedUntil-today+1, 0), lookahead))
}

// ownCost is what the pair's open exposures cost on each day while it is left alone, for
// criticality 1.
func ownCost(today int64, o *outlook, f *future, running *Running) (own [lookahead]float32) {
	var from [lookahead + 1]growth // what begins to count on each day
	for _, open := range running.Open {
		g, back := f.known[open.Advisory], acceptedDays(&open, today)
		from[back].add(g, 1)
		late := min(max(open.FixBy-today+1, int64(back)), lookahead) // first overdue day from today
		from[late].add(g, overdueFactor-1)
	}
	var sum growth
	for s := range own {
		sum.add(from[s], 1)
		own[s] = float32(sum.steady + sum.rising*o.soon[s])
	}
	return own
}
