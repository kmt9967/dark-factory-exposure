package core

import "exposure/internal/version"

// Requirements of releases on other packages, and which packages they bring in (stage 3,
// "Requirements" and "Top-level packages").

// requirement is one package that a release works only with in a range of its versions.
type requirement struct {
	holder *release
	pkg    *pkg
	wants  version.Range
	inside stretch // the releases of pkg in the range
}

// require adds a requirement to a release.
func (r *release) require(p *pkg, wants version.Range) {
	q := &requirement{holder: r, pkg: p, wants: wants, inside: p.stretchOf(wants)}
	r.requires = append(r.requires, q)
	p.requiredBy = append(p.requiredBy, q)
}

// topLevel returns for each of the packages that run together the names of the top-level ones
// from which it can be reached, in package order. Only what the running releases list counts,
// not whether it holds. Packages that require each other in a circle may have none.
func topLevel(runs []running) [][]string {
	requires := make([][]int, len(runs)) // by slot: the slots it requires
	required := make([]bool, len(runs))
	for slot, r := range runs {
		for _, q := range r.release.requires {
			if other, runs := slotOf(runs, q.pkg); runs {
				requires[slot] = append(requires[slot], other)
				required[other] = true
			}
		}
	}
	via := make([][]string, len(runs))
	var top int
	reached := make([]bool, len(runs))
	var follow func(slot int)
	follow = func(slot int) {
		if reached[slot] {
			return
		}
		reached[slot] = true
		via[slot] = append(via[slot], runs[top].release.pkg.name)
		for _, other := range requires[slot] {
			follow(other)
		}
	}
	for top = range runs {
		if !required[top] {
			clear(reached)
			follow(top)
		}
	}
	return via
}
