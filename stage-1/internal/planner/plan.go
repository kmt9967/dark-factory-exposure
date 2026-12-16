package planner

// Plan returns the upgrades of the day's plan. It only reads in, and the same input always gives
// the same plan.
func Plan(in *Input) []Upgrade {
	return startingPlan(in, newestOutside(in.Packages))
}
