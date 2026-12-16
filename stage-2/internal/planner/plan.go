package planner

// Plan returns the upgrades of the day's plan. It only reads in, and the same input always gives
// the same plan.
//
// Every pair of a deployment and a package that can be upgraded today gets a value: the loss
// that an upgrade today avoids, compared with leaving the pair for a later window (value.go).
// The most valuable pairs get the slots. Beyond the fixed amount of work a closed formula
// (index.go) gives the value instead. With Quick the plan is the starting policy's, which needs
// the least work: many requests are waiting then, and an answer in time matters most.
func Plan(in *Input) []Upgrade {
	newest := newestOutside(in.Packages)
	if !in.Quick {
		if plan := bestPlan(in, newest); legal(in, newest, plan) {
			return plan
		}
	}
	return startingPlan(in, newest)
}

// The work of judging is fixed by design. Playing one scenario for one candidate costs one unit;
// drawing one scenario of one package costs some more.
const (
	workUnits       = 40000
	drawUnits       = 12
	mostScenarios   = 160
	fewestScenarios = 16
	// All candidates are judged on the first scenarios, one in firstRound. Only the best, some
	// for each slot, are judged on the others too: chance matters most where the slots run out.
	firstRound = 4
	perSlot    = 3
)

func bestPlan(in *Input, newest [][]int) []Upgrade {
	plan, slots := []Upgrade{}, countSlots(in.Packages)
	if in.Slots <= 0 || len(in.Packages) == 0 {
		return plan
	}
	o := learn(in)
	candidates := quickCandidates(in, o, newest)
	judgeAll(in, o, candidates)
	for i := range candidates {
		c := &candidates[i]
		if !c.closes && c.value <= 0 {
			break
		}
		if slots.used+slots.cost(c.pkg, c.target) > in.Slots {
			continue
		}
		slots.add(c.pkg, c.target)
		plan = append(plan, Upgrade{c.deployment, c.pkg, c.target})
	}
	return plan
}

// judgeAll replaces the quick values by judged ones and sorts again. When there are too many
// candidates for the work allowed, those with the lowest quick values keep their place behind
// the judged ones.
func judgeAll(in *Input, o *outlook, candidates []candidate) {
	closing := 0
	for closing < len(candidates) && candidates[closing].closes {
		closing++
	}
	if closing >= in.Slots {
		candidates = candidates[:closing] // the others cannot get a slot
	}
	futures := make([]*future, len(in.Packages))
	packages := 0
	for i := range candidates {
		if futures[candidates[i].pkg] == nil {
			futures[candidates[i].pkg] = &future{}
			packages++
		}
	}
	// With this many scenarios, both rounds together cost workUnits.
	best := min(len(candidates), perSlot*in.Slots)
	units := drawUnits*packages + best + (len(candidates)-best)/firstRound
	scenarios := min(max(workUnits/max(units, 1), fewestScenarios), mostScenarios)
	first := scenarios / firstRound
	if units*scenarios > workUnits { // even the fewest scenarios are too many for all
		candidates = candidates[:min(len(candidates), workUnits/scenarios)]
		best = min(best, len(candidates))
	}
	prices := o.slotPrices(in)
	drawn := make([]bool, len(in.Packages))
	for i := range candidates {
		c := &candidates[i]
		if !drawn[c.pkg] {
			futures[c.pkg], drawn[c.pkg] = o.newFuture(in, c.pkg, scenarios), true
		}
		c.judge(in, o, futures[c.pkg], &prices, 0, first)
	}
	sortCandidates(candidates)
	for i := range candidates[:best] {
		c := &candidates[i]
		c.judge(in, o, futures[c.pkg], &prices, first, scenarios)
	}
	sortCandidates(candidates[:best])
}
