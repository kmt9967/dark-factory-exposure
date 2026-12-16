package planner

import "math"

// What the planner assumes about carrying out and reporting before it has seen any.
const (
	firstFailed = 0.1  // share of planned upgrades that are not carried out
	failedPrior = 20   // strength of that guess, in upgrades
	firstLate   = 0.1  // share of scans that come a day late or more
	latePrior   = 20   // strength of that guess, in scans
	awayStarts  = 0.02 // chance that a team stops carrying out anything, per day
	awayEnds    = 0.2  // chance that such a team is back the next day
)

// recentDays is how far back Recent reaches, and the last day a scan may be late.
const recentDays = 14

// order is what one plan of the last days asked of one deployment.
type order struct {
	deployment, ago int // days from the plan to today
	upgrades        []Upgrade
	done, failed    int  // as far as a later scan tells
	silent          bool // no scan since
}

// chances says how likely it is that an upgrade planned today does anything.
//
// A planned upgrade that does not show in a later scan has failed. Without a later scan it may
// have failed, or the report may be late. Where everything a team was asked for stays silent
// while late reports are rare, the whole team is probably away, and planning more for it now
// would waste slots.
type chances struct {
	here []float64 // per team: that it carries out upgrades today
	open []float64 // per deployment and package: that no plan upgraded it yet
}

func (c *chances) of(in *Input, d, p int) float64 {
	return c.here[in.Deployments[d].Team] * c.open[d*len(in.Packages)+p]
}

func learnChances(in *Input) *chances {
	teams := 0
	for d := range in.Deployments {
		teams = max(teams, in.Deployments[d].Team+1)
	}
	c := &chances{here: make([]float64, teams), open: make([]float64, len(in.Deployments)*len(in.Packages))}
	for i := range c.open {
		c.open[i] = 1
	}
	orders, unreported := recentOrders(in), unreportedAfter(in)
	failed := float64(firstFailed)
	away := make([][recentDays + 1]float64, teams) // chance per team and days ago
	for round := 0; round < 3; round++ {
		failures, asked := failedPrior*firstFailed, float64(failedPrior)
		for i := range away {
			away[i] = [recentDays + 1]float64{}
		}
		evidence := make([][recentDays + 1]float64, teams) // log likelihood of being there, not away
		for i := range orders {
			o := &orders[i]
			evidence[in.Deployments[o.deployment].Team][o.ago] += o.evidence(failed, unreported)
		}
		for t := range away {
			away[t] = followTeam(&evidence[t])
		}
		for i := range orders {
			o := &orders[i]
			there := 1 - away[in.Deployments[o.deployment].Team][o.ago]
			n := float64(len(o.upgrades))
			asked += there * n
			if o.silent {
				failures += there * n * (1 - o.doneUnseen(failed, unreported[o.ago-1], 0))
			} else {
				failures += there * float64(o.failed)
			}
		}
		failed = failures / asked
	}
	for t := range c.here {
		c.here[t] = 1 - away[t][0]
	}
	for i := range orders {
		o := &orders[i]
		if !o.silent {
			continue
		}
		done := o.doneUnseen(failed, unreported[o.ago-1], away[in.Deployments[o.deployment].Team][o.ago])
		for _, u := range o.upgrades {
			c.open[u.Deployment*len(in.Packages)+u.Package] *= 1 - done
		}
	}
	return c
}

// recentOrders groups the plans of the last days by deployment and says what came of them.
func recentOrders(in *Input) (orders []order) {
	release := make([]int, len(in.Deployments)*len(in.Packages)) // what runs, plus 1
	for d := range in.Deployments {
		for _, r := range in.Deployments[d].Running {
			release[d*len(in.Packages)+r.Package] = r.Release + 1
		}
	}
	at := make([]int, len(in.Deployments)) // the deployment's order in this plan, plus 1
	for _, plan := range in.Recent {
		ago := int(in.Day - plan.Day)
		if ago < 1 || ago > recentDays {
			continue
		}
		clear(at)
		for _, u := range plan.Upgrades {
			if at[u.Deployment] == 0 {
				orders = append(orders, order{deployment: u.Deployment, ago: ago,
					silent: in.Deployments[u.Deployment].LastScan <= plan.Day})
				at[u.Deployment] = len(orders)
			}
			o := &orders[at[u.Deployment]-1]
			o.upgrades = append(o.upgrades, u)
			switch now := release[u.Deployment*len(in.Packages)+u.Package]; {
			case o.silent || now == 0:
			case now > u.Release:
				o.done++
			default:
				o.failed++
			}
		}
	}
	return orders
}

// unreportedAfter is the chance that a change is still unreported after each number of days,
// from how late scans came so far. The first scan of every deployment tells nothing about that.
func unreportedAfter(in *Input) (after [recentDays + 1]float64) {
	total := float64(latePrior)
	var lags [recentDays + 1]float64
	for lag, n := range in.ScanLags {
		lags[lag] = float64(n)
		if lag == 0 {
			lags[lag] = math.Max(0, lags[lag]-float64(len(in.Deployments)))
		} else {
			lags[lag] += latePrior * firstLate / recentDays
		}
		total += float64(n)
	}
	total -= math.Min(float64(in.ScanLags[0]), float64(len(in.Deployments)))
	later := 0.0
	for lag := recentDays; lag >= 0; lag-- {
		after[lag] = later / total
		later += lags[lag]
	}
	return after
}

// evidence is how much more likely what came of the order is when the team was there than when
// it was away, as a logarithm.
func (o *order) evidence(failed float64, unreported [recentDays + 1]float64) float64 {
	if o.done > 0 {
		return 50 // it was there
	}
	all := math.Pow(failed, float64(len(o.upgrades)))
	if !o.silent {
		return math.Log(all)
	}
	return math.Log(all + (1-all)*unreported[o.ago-1])
}

// doneUnseen is the chance that one upgrade of a silent order was carried out.
func (o *order) doneUnseen(failed, unreported, away float64) float64 {
	others := math.Pow(failed, float64(len(o.upgrades)-1)) // all of them failed
	done := (1 - away) * (1 - failed) * unreported
	not := away + (1-away)*failed*(others+(1-others)*unreported)
	return done / (done + not)
}

// followTeam returns how likely a team was away on each day, by days ago, from what came of the
// plans. Being away lasts for days, so every day also tells about the days beside it.
func followTeam(evidence *[recentDays + 1]float64) (away [recentDays + 1]float64) {
	start, end := float64(awayStarts), float64(awayEnds)
	there := func(ago int) float64 { return math.Exp(math.Min(50, evidence[ago])) }
	var before [recentDays + 1][2]float64 // chances of there and away, from the days up to this one
	last := [2]float64{end / (start + end), start / (start + end)}
	for ago := recentDays; ago >= 0; ago-- {
		h := (last[0]*(1-start) + last[1]*end) * there(ago)
		a := last[0]*start + last[1]*(1-end)
		last = [2]float64{h / (h + a), a / (h + a)}
		before[ago] = last
	}
	after := [2]float64{1, 1} // likelihood of the days after this one
	for ago := 0; ago <= recentDays; ago++ {
		h, a := before[ago][0]*after[0], before[ago][1]*after[1]
		away[ago] = a / (h + a)
		th := there(ago) * after[0]
		after = [2]float64{(1-start)*th + start*after[1], end*th + (1-end)*after[1]}
		sum := after[0] + after[1]
		after[0], after[1] = after[0]/sum, after[1]/sum
	}
	return away
}
