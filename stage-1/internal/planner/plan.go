package planner

// Plan returns the upgrades of the day's plan. It only reads in, and the same input always gives
// the same plan.
//
// Every pair of a deployment and a package that can be upgraded today gets a value: the loss
// that an upgrade today avoids, compared with leaving the pair for a later window (value.go).
// The most valuable pairs get the slots. With Quick, or beyond the fixed amount of work, a
// closed formula (index.go) gives the value instead.
func Plan(in *Input) []Upgrade {
	newest := newestOutside(in.Packages)
	if plan := bestPlan(in, newest); legal(in, newest, plan) {
		return plan
	}
	return startingPlan(in, newest)
}

// The work of judging is fixed by design: each candidate costs one unit per scenario, and so
// does each package's preparation in units of preparation.
const (
	workUnits       = 60000 // candidates times scenarios
	mostScenarios   = 96
	fewestScenarios = 12
	preparation     = 12 // units per scenario that a package costs
)

func bestPlan(in *Input, newest [][]int) []Upgrade {
	plan := []Upgrade{}
	if in.Slots <= 0 || len(in.Packages) == 0 {
		return plan
	}
	o := learn(in)
	candidates := quickCandidates(in, o, newest, !in.Quick)
	if !in.Quick {
		judgeAll(in, o, candidates)
	}
	for i := range candidates {
		c := &candidates[i]
		if len(plan) == in.Slots || !c.closes && c.value <= 0 {
			break
		}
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
	units := len(candidates) + preparation*packages
	scenarios := min(max(workUnits/max(units, 1), fewestScenarios), mostScenarios)
	judged := min(len(candidates), workUnits/scenarios-preparation*packages)
	price := o.slotPrice(in)
	ready := make([]bool, len(in.Packages))
	for i := range candidates[:judged] {
		c := &candidates[i]
		if !ready[c.pkg] {
			futures[c.pkg], ready[c.pkg] = o.newFuture(in, c.pkg, scenarios), true
		}
		c.judge(in, o, futures[c.pkg], price)
	}
	sortCandidates(candidates[:judged])
}
