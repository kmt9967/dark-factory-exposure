package planner

import (
	"math"
	"math/bits"
)

const (
	// priceSteps is the work spent on finding the prices; the first third finds their level,
	// the rest tells the days of the week apart.
	priceSteps = 120
	priceStep  = 0.2 // how strongly a day's price follows its demand in one step
	// preference is how sharply a deployment prefers its cheaper window days: a day that costs
	// twice as much gets 2^-preference of the upgrades. It only keeps the search smooth.
	preference = 8
	// aging is the number of releases a version falls behind, about, between two upgrades.
	aging = 5
)

const (
	// level corrects the model of learnPrices. It asks for more slots than the pairs do in play,
	// where teams upgrade too and a pair often waits for its window.
	level = 0.25
	// together makes a shared upgrade cheaper than its slot divided by those who need it: the
	// slot is often spent for the others anyway.
	together = 1.5
	// needAgain is about how many days pass until a deployment that needs no upgrade of a package
	// today needs the next one.
	needAgain = 40
	// backlogDays is how long a price that today's plan shows to be too low or high stays so.
	backlogDays = 20
	// mostCorrection bounds how far today's plan may move a price.
	mostCorrection = 5.0
)

// slotPrices is what later upgrades cost, by day from today.
type slotPrices struct {
	slot [lookahead]float64 // price of one slot
	// Of each shared package, the criticality of the deployments that would share a slot spent
	// on that day: those that may be upgraded then and, as far as can be told, need it.
	sharing [][lookahead]float64
}

// upgrade returns what a later upgrade of package p costs a deployment, for each unit of its
// criticality. The deployments that share a slot pay in proportion to their criticality, as
// they gain in proportion to it.
func (s *slotPrices) upgrade(in *Input, p, criticality int) (price [lookahead]float32) {
	for ahead := range price {
		units := float64(criticality)
		if in.Packages[p].Shared {
			units = math.Max(1, together*s.sharing[p][ahead])
		}
		price[ahead] = float32(s.slot[ahead] / units)
	}
	return price
}

// correct moves the prices towards what today's last slot is worth. The model of learnPrices
// knows the long run only; today's plan shows how much is waiting now.
func (s *slotPrices) correct(lastSlot float64) {
	ratio := math.Min(mostCorrection, math.Max(1/mostCorrection, lastSlot/s.slot[0]))
	for ahead := range s.slot {
		s.slot[ahead] *= 1 + (ratio-1)*math.Exp(-float64(ahead)/backlogDays)
	}
}

// learnPrices finds what one slot is worth in the long run, by day of the week.
//
// A pair whose weight grows by g a day is best upgraded every sqrt(2*price/g) days, unless that
// is further than the planner looks ahead; the pairs of a shared package that can be upgraded
// together count as one. The prices are those at which all of them ask, on each day of the week,
// for as many slots as there usually are. A deployment asks on the cheapest of its window days,
// so a day with few slots costs more only as far as deployments have no other.
func (o *outlook) learnPrices(in *Input, newest [][]int) *slotPrices {
	slots, plain, shared := usualSlots(in), o.groupByWindows(in), o.sharedGrowth(in)
	var week [7]float64
	for k := range week {
		week[k] = 1
	}
	for step := 0; step < priceSteps; step++ {
		wanted := demand(plain, &week)
		sharedDemand(shared, &week, &wanted)
		if step < priceSteps/3 {
			change := math.Min(4, math.Max(0.25, excess(total(&wanted), total(&slots))))
			for k := range week {
				week[k] *= change
			}
			continue
		}
		for k := range week {
			week[k] *= math.Pow(excess(wanted[k], slots[k]), priceStep)
		}
	}
	prices := &slotPrices{sharing: sharing(in, newest)}
	for ahead := range prices.slot {
		prices.slot[ahead] = level * week[(in.Day+int64(ahead))%7]
	}
	return prices
}

// sharing is slotPrices.sharing. A deployment with an exposure to close needs the next upgrade
// on any day; but if it may be upgraded today, it probably is and starts afresh.
func sharing(in *Input, newest [][]int) [][lookahead]float64 {
	units := make([][lookahead]float64, len(in.Packages))
	var afresh [lookahead]float64 // the chance to need an upgrade again by each day
	for ahead := range afresh {
		afresh[ahead] = 1 - math.Exp(-float64(ahead)/needAgain)
	}
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		days := openDays(deployment, in.Day)
		for r := range deployment.Running {
			running := &deployment.Running[r]
			p := running.Package
			if !in.Packages[p].Shared {
				continue
			}
			waits := days&1 == 0 && closable(running, newest[p])
			for later := days &^ 1; later != 0; later &= later - 1 {
				ahead, need := bits.TrailingZeros64(later), 1.0
				if !waits {
					need = afresh[ahead]
				}
				units[p][ahead] += need * float64(deployment.Criticality)
			}
		}
	}
	return units
}

// excess is demand over supply, kept finite when either is zero.
func excess(wanted, slots float64) float64 { return (wanted + 0.01) / (slots + 0.01) }

func total(week *[7]float64) (sum float64) {
	for _, x := range week {
		sum += x
	}
	return sum
}

// windowGroup holds the pairs of all deployments that share the same windows.
type windowGroup struct {
	windows [7]bool
	roots   []float64 // sqrt(g/2) of each pair: it is upgraded every sqrt(price)/root days
}

func (o *outlook) groupByWindows(in *Input) []windowGroup {
	hit := o.agingHit()
	index := map[[7]bool]int{}
	var groups []windowGroup
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		i, known := index[deployment.Windows]
		if !known {
			i = len(groups)
			index[deployment.Windows] = i
			groups = append(groups, windowGroup{windows: deployment.Windows})
		}
		for _, r := range deployment.Running {
			if in.Packages[r.Package].Shared {
				continue
			}
			growth := float64(deployment.Criticality) * o.advisoryRate[r.Package] * hit * o.meanWeight
			groups[i].roots = append(groups[i].roots, math.Sqrt(growth/2))
		}
	}
	return groups
}

// demand returns how many upgrades the groups ask for on each day of the week.
func demand(groups []windowGroup, prices *[7]float64) (wanted [7]float64) {
	for i := range groups {
		cheapest := math.Inf(1)
		for k, open := range groups[i].windows {
			if open {
				cheapest = math.Min(cheapest, prices[k])
			}
		}
		price, perDay := math.Sqrt(cheapest), 0.0
		for _, root := range groups[i].roots {
			if price < root*lookahead {
				perDay += root
			}
		}
		perDay /= price
		var share [7]float64
		for k, open := range groups[i].windows {
			if open {
				share[k] = math.Pow(cheapest/prices[k], preference)
			}
		}
		for k, all := range share {
			if all > 0 {
				wanted[k] += 7 * perDay * share[k] / total(&share)
			}
		}
	}
	return wanted
}

// usualSlots is the mean number of slots by day of the week, today's included. A day of the
// week that had no plan yet counts as the mean of the others.
func usualSlots(in *Input) (slots [7]float64) {
	sum, plans := in.PastSlots, in.PastPlans
	sum[in.Day%7] += int64(in.Slots)
	plans[in.Day%7]++
	mean, seen := 0.0, 0.0
	for k := range slots {
		if plans[k] > 0 {
			slots[k] = float64(sum[k]) / float64(plans[k])
			mean += slots[k]
			seen++
		}
	}
	for k := range slots {
		if plans[k] == 0 {
			slots[k] = mean / seen
		}
	}
	return slots
}

// agingHit is the chance that a new advisory covers what a deployment runs.
func (o *outlook) agingHit() (hit float64) {
	for k := 0; k < aging; k++ {
		hit += o.hit[k] / aging
	}
	return hit
}

// sharedGrowth is the weight that each shared package gathers a day on the deployments waiting
// for each day of the week. One with several windows counts in equal parts for each.
func (o *outlook) sharedGrowth(in *Input) [][7]float64 {
	growth, hit := make([][7]float64, len(in.Packages)), o.agingHit()
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		windows := 0.0
		for _, open := range deployment.Windows {
			if open {
				windows++
			}
		}
		for _, r := range deployment.Running {
			if !in.Packages[r.Package].Shared {
				continue
			}
			g := float64(deployment.Criticality) * o.advisoryRate[r.Package] * hit * o.meanWeight
			for k, open := range deployment.Windows {
				if open {
					growth[r.Package][k] += g / windows
				}
			}
		}
	}
	return growth
}

// sharedDemand adds the slots that shared packages ask for: on a day of the week, a package
// takes at most one for all who wait for that day.
func sharedDemand(growth [][7]float64, prices, wanted *[7]float64) {
	for p := range growth {
		for k, g := range growth[p] {
			if g <= 0 {
				continue
			}
			if every := math.Max(7, math.Sqrt(2*prices[k]/g)); every < lookahead {
				wanted[k] += 7 / every
			}
		}
	}
}
