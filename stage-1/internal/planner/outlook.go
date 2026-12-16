package planner

import "math"

// What the planner assumes where neither the specification nor the data say anything.
const (
	// meanRemaining is the expected number of days left. Nobody tells the service when the
	// quarter ends; from any day of a quarter about half of it is left on average. A day s days
	// ahead therefore counts exp(-s/meanRemaining), the chance that it is still played.
	meanRemaining = 45
	// lookahead is how many days ahead a decision is followed.
	lookahead = 60
	// maxStale is how many releases behind the newest a version is told apart.
	maxStale = 24
	// Strength of the first guesses below, in observations.
	ratePrior, delayPrior = 3, 5
	// firstExploitDelay is the first guess of the mean days from publication to exploitation.
	firstExploitDelay = 10
)

// pattern is what one past advisory looked like when it was published. Future advisories are
// drawn from these.
type pattern struct {
	covers               [maxStale]bool // by staleness: 0 is the newest release of that day
	severity, likelihood float64
}

// outlook is what the planner has learned from everything the service was told.
type outlook struct {
	advisoryRate []float64 // expected advisories a day, per package
	releaseRate  []float64 // expected releases a day, per package
	patterns     []pattern
	fixDelays    []int             // days from an advisory no release fixed to its fix
	exploitDelay float64           // mean days from publication to exploitation
	hit          [maxStale]float64 // chance that a new advisory covers a version this stale
	meanWeight   float64           // mean severity of an advisory times its expected factor
}

func learn(in *Input) *outlook {
	o := &outlook{fixDelays: []int{3, 7}}
	// Four made-up advisories stand in until real ones arrive: everything older than a fix.
	for _, newest := range []int{0, 1, 2, 4} {
		p := pattern{severity: 60, likelihood: 100}
		for k := newest; k < maxStale; k++ {
			p.covers[k] = true
		}
		o.patterns = append(o.patterns, p)
	}
	for p := range in.Packages {
		for a := range in.Packages[p].Advisories {
			o.observe(&in.Packages[p], &in.Packages[p].Advisories[a])
		}
	}
	o.learnExploitDelay(in)
	o.learnRates(in)
	for i := range o.patterns {
		p := &o.patterns[i]
		o.meanWeight += p.severity * (1 + (exploitedFactor-1)*p.likelihood/1000)
		for k, covered := range p.covers {
			if covered {
				o.hit[k]++
			}
		}
	}
	o.meanWeight /= float64(len(o.patterns))
	for k := range o.hit {
		o.hit[k] /= float64(len(o.patterns))
	}
	return o
}

// observe records which releases of its day an advisory covered, and how long its fix took if
// the newest of them was covered.
func (o *outlook) observe(pkg *Package, a *Advisory) {
	seen := pattern{severity: float64(a.Severity), likelihood: float64(a.Likelihood)}
	stale, covered := 0, false
	fix := int64(-1) // first later release, newer than all of that day, outside the advisory
	for i := len(pkg.Releases) - 1; i >= 0 && stale < maxStale; i-- {
		day := pkg.Releases[i].Day
		if day > a.Published {
			if stale == 0 && !a.Inside[i] && (fix < 0 || day < fix) {
				fix = day
			}
			continue
		}
		covered = a.Inside[i]
		if stale == 0 && covered && fix >= 0 {
			o.fixDelays = append(o.fixDelays, int(fix-a.Published))
		}
		seen.covers[stale] = covered
		stale++
	}
	if stale == 0 {
		return // the package had no release yet: nothing to learn about versions
	}
	for ; stale < maxStale; stale++ {
		seen.covers[stale] = covered
	}
	o.patterns = append(o.patterns, seen)
}

// learnExploitDelay is the usual estimate of a mean waiting time when some waits are not over:
// all days waited, divided by the exploitations seen. An advisory not exploited so far counts
// with the chance that its exploitation is still to come.
func (o *outlook) learnExploitDelay(in *Input) {
	waited, seen := float64(delayPrior*firstExploitDelay), float64(delayPrior)
	o.exploitDelay = firstExploitDelay
	for p := range in.Packages {
		for a := range in.Packages[p].Advisories {
			adv := &in.Packages[p].Advisories[a]
			if adv.Exploited >= 0 {
				waited += float64(adv.Exploited - adv.Published)
				seen++
			} else {
				age := float64(in.Day - adv.Published)
				waited += age * o.stillToCome(float64(adv.Likelihood), age)
			}
		}
	}
	o.exploitDelay = math.Max(1, waited/seen)
}

// stillToCome is the chance that an advisory not exploited for age days will be.
func (o *outlook) stillToCome(likelihood, age float64) float64 {
	later := likelihood / 1000 * math.Exp(-age/o.exploitDelay)
	never := 1 - likelihood/1000
	if later+never <= 0 {
		return 1
	}
	return later / (later + never)
}

// learnRates estimates each package's advisories and releases a day. The first guess for a
// package is the fleet's rate, for advisories in proportion to how many deployments run it.
func (o *outlook) learnRates(in *Input) {
	packages, days := float64(len(in.Packages)), float64(in.Day+1)
	users, installs := make([]float64, len(in.Packages)), 0.0
	for d := range in.Deployments {
		for _, r := range in.Deployments[d].Running {
			users[r.Package]++
			installs++
		}
	}
	later := make([]float64, len(in.Packages)) // releases after day 0, the day history arrives
	advisories, releases := 1.0, 1.0
	for p := range in.Packages {
		for _, r := range in.Packages[p].Releases {
			if r.Day > 0 {
				later[p]++
			}
		}
		releases += later[p]
		advisories += float64(len(in.Packages[p].Advisories))
	}
	rate := func(seen, guess float64) float64 {
		return (seen + ratePrior) / (days + ratePrior/guess)
	}
	for p := range in.Packages {
		share := (users[p] + 1) / (installs + packages)
		o.advisoryRate = append(o.advisoryRate,
			rate(float64(len(in.Packages[p].Advisories)), advisories/days*share))
		o.releaseRate = append(o.releaseRate, rate(later[p], releases/days/packages))
	}
}

// expectedFactor is the expected exploitation factor, ahead days from now, of an advisory that
// was published age days ago and has not been exploited.
func (o *outlook) expectedFactor(likelihood, age, ahead float64) float64 {
	return 1 + (exploitedFactor-1)*o.stillToCome(likelihood, age)*
		(1-math.Exp(-ahead/o.exploitDelay))
}

// slotPrice is the loss one slot is worth in the long run. A pair whose weight grows by g a day
// is best upgraded every sqrt(2*price/g) days; the price is the one at which all pairs together
// ask for as many slots a day as there are. Pairs that would wait longer than the planner looks
// ahead are not upgraded at all.
func (o *outlook) slotPrice(in *Input) float64 {
	slots := (float64(in.PastSlots) + float64(in.Slots)) / float64(in.PastPlans+1)
	hit := 0.0 // a version ages between two upgrades: take the mean of the first few releases
	const aging = 5
	for k := 0; k < aging; k++ {
		hit += o.hit[k] / aging
	}
	var growth []float64
	for d := range in.Deployments {
		for _, r := range in.Deployments[d].Running {
			growth = append(growth, float64(in.Deployments[d].Criticality)*
				o.advisoryRate[r.Package]*hit*o.meanWeight)
		}
	}
	low, high := 0.0, 1e12
	for i := 0; i < 60; i++ {
		price, wanted := (low+high)/2, 0.0
		for _, g := range growth {
			if every := math.Sqrt(2 * price / g); every < lookahead {
				wanted += 1 / every
			}
		}
		if wanted > slots {
			low = price
		} else {
			high = price
		}
	}
	return low
}
