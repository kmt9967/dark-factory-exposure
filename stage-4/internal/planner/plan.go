package planner

import "exposure/internal/rules"

// Plan returns the upgrades of the day's plan. It only reads in, and the same input always gives
// the same plan.
//
// Every pair of a deployment and a package that can be upgraded today gets a value for each of
// the package's newest releases: the loss that moving there today avoids, compared with leaving
// the pair for a later day (value.go). It follows both through sampled futures of the package
// (future.go), where a later upgrade costs the price of a slot (price.go), or a share of it when
// deployments upgrade together. From the pairs come the sets of upgrades of one deployment that
// rule 3 allows together (sets.go). The slots then go, offer by offer, to what adds the most for
// each slot: one set, or a few releases of shared packages for every deployment that gains by a
// set of them (choose.go). Where that search was cut short, the plan is compared with the one of
// rules.Quick, and the one that avoids more loss is taken (rival.go).
//
// When slots are left though nothing more gains, rule 4 still asks to close what a set can close.
// rules.Settle, which every plan goes through, adds that.
//
// With Quick the plan is that of rules.Quick, which needs the least work: many requests are waiting
// then, and an answer in time matters most.
func Plan(in *Input) []Upgrade {
	if in.Quick || in.Slots <= 0 {
		return rules.Quick(in)
	}
	o := learn(in)
	packages := judgeAll(in, o, newestOutside(in.Packages))
	m := spend(in, packages)
	if !m.cut {
		return m.upgrades()
	}
	return best(in, o, packages, m.upgrades())
}
