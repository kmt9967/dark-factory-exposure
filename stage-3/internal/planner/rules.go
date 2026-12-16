package planner

// Factors of an exposure's weight (specification §11).
const (
	exploitedFactor = 10
	overdueFactor   = 5
)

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

// closable says whether some newer release closes at least one open exposure.
func closable(running *Running, newest []int) bool {
	for _, o := range running.Open {
		if newest[o.Advisory] > running.Release {
			return true
		}
	}
	return false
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
