package planner

import "math"

var dailyDiscount = float32(math.Exp(-1.0 / meanRemaining))

// pair is a package on a deployment that a plan may upgrade today.
type pair struct {
	deployment int
	running    *Running
	closes     bool   // some release closes one of its exposures
	days       uint64 // bit s: the deployment may be upgraded s days from today
	course     *course
	value      [newestTargets]float64 // loss avoided by moving to each target today
}

// course is what lies ahead of a deployment once it runs one of a scenario's versions: the
// cheapest upgrades on its later days. Costs are for criticality 1, so every pair of a package
// that can be upgraded on the same days at the same price shares it.
type course struct {
	days     uint64
	price    [lookahead]float32     // of an upgrade, by day from today
	cheapest []float32              // by scenario and day: what upgrading on that day costs in all
	moved    [newestTargets]float64 // what moving to each target today costs, over the scenarios
}

// openDays returns the days on which the deployment may be upgraded: bit 0 is today.
func openDays(d *Deployment, today int64) (days uint64) {
	for s := 0; s < lookahead; s++ {
		if d.openOn(today + int64(s)) {
			days |= 1 << s
		}
	}
	return days
}

// follow works the course out for every scenario: from the last day back, it keeps for every
// version what running it costs from then on when each upgrade is made where it saves most.
func (c *course) follow(f *future) {
	c.cheapest = make([]float32, len(f.scenarios)*lookahead)
	for i := range f.scenarios {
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

// judge sets the pair's values: what it costs to leave it as it is today, less what it costs to
// move it to each target, both with the cheapest way on afterwards.
func (p *pair) judge(in *Input, o *outlook, f *future) {
	own, arrivals := ownCost(in.Day, o, f, p.running), f.arrivalsOn(p.running.Release)
	left := 0.0
	for i := range f.scenarios {
		arrive, cheapest := arrivals[i*lookahead:][:lookahead], p.course.cheapest[i*lookahead:][:lookahead]
		leave := float32(0)
		for s := lookahead - 1; s > 0; s-- {
			leave = own[s] + arrive[s] + dailyDiscount*leave
			if p.days>>s&1 == 1 {
				leave = min(leave, cheapest[s])
			}
		}
		left += float64(own[0] + dailyDiscount*leave)
	}
	scale := float64(in.Deployments[p.deployment].Criticality) / float64(len(f.scenarios))
	for t, target := range f.targets {
		if target > p.running.Release {
			p.value[t] = (left - p.course.moved[t]) * scale
		}
	}
}

// ownCost is what the pair's open exposures cost on each day while it is left alone, for
// criticality 1.
func ownCost(today int64, o *outlook, f *future, running *Running) (own [lookahead]float32) {
	var from [lookahead + 1]growth // what begins to count on each day
	for _, open := range running.Open {
		g := f.known[open.Advisory]
		from[0].add(g, 1)
		late := min(max(open.FixBy-today+1, 0), lookahead) // first overdue day from today
		from[late].add(g, overdueFactor-1)
	}
	var sum growth
	for s := range own {
		sum.add(from[s], 1)
		own[s] = float32(sum.steady + sum.rising*o.soon[s])
	}
	return own
}
