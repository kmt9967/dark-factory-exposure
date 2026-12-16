package planner

import "math"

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

// slotPrices returns what one slot is worth in the long run, by day from today.
//
// A pair whose weight grows by g a day is best upgraded every sqrt(2*price/g) days, unless that
// is further than the planner looks ahead. The prices are those at which all pairs together ask,
// on each day of the week, for as many slots as there usually are. A deployment asks on the
// cheapest of its window days, so a day with few slots costs more only as far as deployments
// have no other.
func (o *outlook) slotPrices(in *Input) [lookahead]float64 {
	slots, groups := usualSlots(in), o.groupByWindows(in)
	var prices [7]float64
	for k := range prices {
		prices[k] = 1
	}
	for step := 0; step < priceSteps; step++ {
		wanted := demand(groups, &prices)
		if step < priceSteps/3 {
			level := math.Min(4, math.Max(0.25, excess(total(&wanted), total(&slots))))
			for k := range prices {
				prices[k] *= level
			}
			continue
		}
		for k := range prices {
			prices[k] *= math.Pow(excess(wanted[k], slots[k]), priceStep)
		}
	}
	var ahead [lookahead]float64
	for s := range ahead {
		ahead[s] = prices[(in.Day+int64(s))%7]
	}
	return ahead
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
	hit := 0.0
	for k := 0; k < aging; k++ {
		hit += o.hit[k] / aging
	}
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
