package planner

// Factors of an exposure's weight (specification §11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

// weight is the weight of an open exposure on day (specification §11).
func weight(criticality int, a *Advisory, fixBy, day int64) int64 {
	w := int64(criticality) * int64(a.Severity)
	if a.Exploited >= 0 && a.Exploited <= day {
		w *= exploitedFactor
	}
	if day > fixBy {
		w *= overdueFactor
	}
	return w
}

// daysToFix is how many days after opening an exposure is due (specification §9).
func daysToFix(severity int) int64 {
	switch {
	case severity >= 90:
		return 7
	case severity >= 70:
		return 30
	case severity >= 40:
		return 90
	}
	return 180
}

// inWindow says whether the deployment may be upgraded on day.
func inWindow(d *Deployment, day int64) bool { return d.Windows[day%7] }

// newestOutside returns, for every package and advisory, the newest release outside the
// advisory, or -1. An upgrade can close an exposure exactly when this is newer than what runs.
func newestOutside(packages []Package) [][]int {
	all := make([][]int, len(packages))
	for p := range packages {
		newest := make([]int, len(packages[p].Advisories))
		for a := range newest {
			inside := packages[p].Advisories[a].Inside
			i := len(packages[p].Releases) - 1
			for i >= 0 && inside[i] {
				i--
			}
			newest[a] = i
		}
		all[p] = newest
	}
	return all
}

// legal checks a plan against rules 3 and 4 of specification §1.
func legal(in *Input, newest [][]int, plan []Upgrade) bool {
	if len(plan) > in.Slots {
		return false
	}
	planned := make(map[[2]int]int, len(plan))
	for _, u := range plan {
		pair := [2]int{u.Deployment, u.Package}
		if _, twice := planned[pair]; twice {
			return false
		}
		planned[pair] = u.Release
	}
	found := 0
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		open := inWindow(deployment, in.Day)
		for r := range deployment.Running {
			running := &deployment.Running[r]
			target, taken := planned[[2]int{d, running.Package}]
			if taken {
				if !open || target <= running.Release ||
					target >= len(in.Packages[running.Package].Releases) {
					return false
				}
				found++
			} else if open && len(plan) < in.Slots && closable(running, newest[running.Package]) {
				return false // a free slot could have closed an exposure
			}
		}
	}
	return found == len(plan) // every upgrade names a package its deployment runs
}

// closable says whether some newer release closes at least one open exposure.
func closable(running *Running, newest []int) bool {
	for _, o := range running.Open {
		if newest[o.Advisory] > running.Release {
			return true
		}
	}
	return false
}
