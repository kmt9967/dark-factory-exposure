package planner

import "math"

var dailyDiscount = float32(math.Exp(-1.0 / meanRemaining))

// judge works out what upgrading the pair today is worth, and the best target.
//
// For every scenario it finds the cheapest way on, day by day from the last one back, once when
// the pair is left as it is today and once for each target it may move to. On each later window
// the pair may be upgraded at the price of a slot. The value of today's slot is the mean
// difference between leaving the pair and the best target.
//
// It plays the scenarios from first up to end; those before first must have been played already.
func (c *candidate) judge(in *Input, o *outlook, f *future, price float64, first, end int) {
	deployment, pkg := &in.Deployments[c.deployment], &in.Packages[c.pkg]
	slot := float32(price / float64(deployment.Criticality)) // costs are for criticality 1

	if c.own == nil {
		c.own = ownCost(in, o, f, pkg, c.running)
	}
	var window [lookahead]bool
	for s := range window {
		window[s] = deployment.Windows[(in.Day+int64(s))%7]
	}
	arrivals := f.arrivalsOn(c.running.Release, len(pkg.Releases))
	for i := first; i < end; i++ {
		c.left += f.scenarios[i].follow(c.own, arrivals[i*lookahead:(i+1)*lookahead],
			&window, slot, c.moved[:len(f.targets)])
	}

	best := -1
	for t := len(f.targets) - 1; t >= 0 && f.targets[t] > c.running.Release; t-- {
		if c.closes && !closesAny(pkg, c.running, f.targets[t]) {
			continue // rule 4 needs an upgrade that closes something
		}
		if best < 0 || c.moved[t] < c.moved[best] {
			best = t
		}
	}
	if best < 0 {
		return // only an older release closes anything: keep the quick choice and value
	}
	c.target = f.targets[best]
	c.value = (c.left - c.moved[best]) / float64(end) * float64(deployment.Criticality)
}

// ownCost is what the pair's open exposures cost on each day while it is left alone, for
// criticality 1.
func ownCost(in *Input, o *outlook, f *future, pkg *Package, running *Running) *[lookahead]float32 {
	var own [lookahead]float32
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
	return &own
}

// follow returns the cost of leaving the pair alone today and adds to moved the cost of moving
// to each target today.
func (sc *scenario) follow(own *[lookahead]float32, arrivals []float32, window *[lookahead]bool,
	slot float32, moved []float64) float64 {
	versions := len(sc.released)
	var ahead [newestTargets + mostReleases]float32 // cost from the next day on, per version
	leave := float32(0)
	for s := lookahead - 1; s > 0; s-- {
		today := sc.cost[s*versions : (s+1)*versions]
		cheapest := float32(math.MaxFloat32) // among the versions newer than v
		for v := versions - 1; v >= 0; v-- {
			if sc.released[v] > s {
				continue
			}
			stay := today[v] + dailyDiscount*ahead[v]
			ahead[v] = stay
			if window[s] && cheapest+slot < stay {
				ahead[v] = cheapest + slot
			}
			cheapest = min(cheapest, stay)
		}
		leave = own[s] + arrivals[s] + dailyDiscount*leave
		if window[s] && cheapest+slot < leave {
			leave = cheapest + slot
		}
	}
	for t := range moved {
		moved[t] += float64(sc.cost[t] + dailyDiscount*ahead[t])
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
