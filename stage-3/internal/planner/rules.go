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

// openOn says whether the deployment may be upgraded on day: in one of its windows and not frozen.
func openOn(d *Deployment, day int64) bool {
	if !d.Windows[day%7] {
		return false
	}
	for _, f := range d.Frozen {
		if f.From <= day && day <= f.Until {
			return false
		}
	}
	return true
}

// newestOutside returns, for every package and advisory, the newest release outside the
// advisory that a plan may move to, or -1. An upgrade can close an exposure exactly when this is
// newer than what runs.
func newestOutside(packages []Package) [][]int {
	all := make([][]int, len(packages))
	for p := range packages {
		newest, releases := make([]int, len(packages[p].Advisories)), packages[p].Releases
		for a := range newest {
			inside := packages[p].Advisories[a].Inside
			i := len(releases) - 1
			for i >= 0 && (inside[i] || releases[i].Yanked) {
				i--
			}
			newest[a] = i
		}
		all[p] = newest
	}
	return all
}

// slotCount counts the slots a growing plan takes: one for every release of a shared package
// on it, and one for every upgrade of any other package.
type slotCount struct {
	packages []Package
	used     int
	shared   [][]bool // for a shared package, the releases that have a slot
}

func countSlots(packages []Package) *slotCount {
	return &slotCount{packages: packages, shared: make([][]bool, len(packages))}
}

// cost is how many more slots moving one more deployment to the release takes.
func (c *slotCount) cost(pkg, release int) int {
	if c.shared[pkg] != nil && c.shared[pkg][release] {
		return 0
	}
	return 1
}

func (c *slotCount) add(pkg, release int) {
	c.used += c.cost(pkg, release)
	if !c.packages[pkg].Shared {
		return
	}
	if c.shared[pkg] == nil {
		c.shared[pkg] = make([]bool, len(c.packages[pkg].Releases))
	}
	c.shared[pkg][release] = true
}

// legal checks a plan against rules 3 and 4 of specification §1, with slots counted as in
// "Plans" of stage 2.
func legal(in *Input, newest [][]int, plan []Upgrade) bool {
	slots := countSlots(in.Packages)
	planned := make(map[[2]int]int, len(plan))
	for _, u := range plan {
		pair := [2]int{u.Deployment, u.Package}
		if _, twice := planned[pair]; twice {
			return false
		}
		planned[pair] = u.Release
		if u.Release < 0 || u.Release >= len(in.Packages[u.Package].Releases) {
			return false
		}
		slots.add(u.Package, u.Release)
	}
	if slots.used > in.Slots {
		return false
	}
	found := 0
	for d := range in.Deployments {
		deployment := &in.Deployments[d]
		open := openOn(deployment, in.Day)
		for r := range deployment.Running {
			running := &deployment.Running[r]
			target, taken := planned[[2]int{d, running.Package}]
			if taken {
				releases := in.Packages[running.Package].Releases
				if !open || target <= running.Release || releases[target].Yanked {
					return false
				}
				found++
			} else if open && slots.used < in.Slots && closable(running, newest[running.Package]) {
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
