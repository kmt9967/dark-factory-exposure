package planner

import "math"

var dailyDiscount = float32(math.Exp(-1.0 / meanRemaining))

// judgement is what judging a pair has worked out so far.
type judgement struct {
	own   [lookahead]float32     // cost of its open exposures by day, for criticality 1
	left  float64                // cost of leaving it alone today, summed over the scenarios
	moved [newestTargets]float64 // cost of moving to each target today, summed likewise
}

// judge works out what upgrading the pair today is worth, and the best target.
//
// For every scenario it finds the cheapest way on, day by day from the last one back, once when
// the pair is left as it is today and once for each target it may move to. On each later window
// the pair may be upgraded at the price of a slot. The value of today's slot is the mean
// difference between leaving the pair and the best target.
//
// It plays the scenarios from first up to end; those before first must have been played already.
func (c *candidate) judge(in *Input, o *outlook, f *future, prices *[lookahead]float64, first, end int) {
	deployment, pkg := &in.Deployments[c.deployment], &in.Packages[c.pkg]
	var slot [lookahead]float32 // the price of a slot by day; costs are for criticality 1
	for s := range slot {
		slot[s] = float32(prices[s] / float64(deployment.Criticality))
	}

	if c.judged == nil {
		c.judged = &judgement{own: ownCost(in, o, f, pkg, c.running)}
	}
	j := c.judged
	var window [lookahead]bool
	for s := range window {
		window[s] = deployment.Windows[(in.Day+int64(s))%7]
	}
	arrivals := f.arrivalsOn(c.running.Release, len(pkg.Releases))
	for i := first; i < end; i++ {
		j.left += f.scenarios[i].follow(&j.own, arrivals[i*lookahead:(i+1)*lookahead],
			&window, &slot, j.moved[:len(f.targets)])
	}

	best := -1
	for t := len(f.targets) - 1; t >= 0 && f.targets[t] > c.running.Release; t-- {
		if c.closes && !closesAny(pkg, c.running, f.targets[t]) {
			continue // rule 4 needs an upgrade that closes something
		}
		if best < 0 || j.moved[t] < j.moved[best] {
			best = t
		}
	}
	if best < 0 {
		return // only an older release closes anything: keep the quick choice and value
	}
	c.target = f.targets[best]
	c.value = (j.left - j.moved[best]) / float64(end) * float64(deployment.Criticality)
}

// ownCost is what the pair's open exposures cost on each day while it is left alone, for
// criticality 1.
func ownCost(in *Input, o *outlook, f *future, pkg *Package, running *Running) (own [lookahead]float32) {
	for _, open := range running.Open {
		curve := f.curve(o, in, pkg, open.Advisory)
		late := int(min(max(open.FixBy-in.Day+1, 0), lookahead)) // first overdue day from today
		for s, w := range curve[:late] {
			own[s] += w
		}
		for s, w := range curve[late:] {
			own[late+s] += overdueFactor * w
		}
	}
	return own
}

// follow returns the cost of leaving the pair alone today and adds to moved the cost of moving
// to each target today.
func (sc *scenario) follow(own *[lookahead]float32, arrivals []float32, window *[lookahead]bool,
	slot *[lookahead]float32, moved []float64) float64 {
	versions := len(sc.released)
	var cost [newestTargets + mostReleases]float32 // from the next day on, per version
	leave := float32(0)
	out := versions // versions released by day s: they are in order of release
	for s := lookahead - 1; s > 0; s-- {
		for sc.released[out-1] > s {
			out--
		}
		today, ahead := sc.cost[s*versions:][:out], cost[:out]
		leave = own[s] + arrivals[s] + dailyDiscount*leave
		if !window[s] {
			for v := range today {
				ahead[v] = today[v] + dailyDiscount*ahead[v]
			}
			continue
		}
		cheapest := float32(math.MaxFloat32) // upgrading to a version newer than v, with its slot
		for v := out - 1; v >= 0; v-- {
			stay := today[v] + dailyDiscount*ahead[v]
			ahead[v] = min(stay, cheapest)
			cheapest = min(cheapest, stay+slot[s])
		}
		leave = min(leave, cheapest)
	}
	for t := range moved {
		moved[t] += float64(sc.cost[t] + dailyDiscount*cost[t])
	}
	return float64(own[0] + dailyDiscount*leave)
}

// closesAny says whether moving to target closes one of the pair's open exposures.
func closesAny(pkg *Package, running *Running, target int) bool {
	for _, open := range running.Open {
		if !pkg.Advisories[open.Advisory].Inside[target] {
			return true
		}
	}
	return false
}
