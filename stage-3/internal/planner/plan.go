package planner

// Plan returns the upgrades of the day's plan. It only reads in, and the same input always gives
// the same plan.
//
// Every pair of a deployment and a package that can be upgraded today gets a value for each of
// the package's newest releases: the loss that moving there today avoids, compared with leaving
// the pair for a later day (value.go). It follows both through sampled futures of the package
// (future.go), where a later upgrade costs the price of a slot (price.go), or a share of it when
// deployments upgrade together. The slots then go, one by one, to what adds the most value: one
// plain pair, or one release of a shared package for all who gain by it (choose.go).
//
// With Quick the plan is the starting policy's, which needs the least work: many requests are
// waiting then, and an answer in time matters most.
func Plan(in *Input) []Upgrade {
	newest := newestOutside(in.Packages)
	if !in.Quick {
		if plan := bestPlan(in, newest); legal(in, newest, plan) {
			return plan
		}
	}
	return startingPlan(in, newest)
}

func bestPlan(in *Input, newest [][]int) []Upgrade {
	if in.Slots <= 0 || len(in.Packages) == 0 {
		return []Upgrade{}
	}
	return choose(in, newest, judgeAll(in, learn(in), newest))
}
