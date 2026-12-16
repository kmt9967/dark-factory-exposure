package core

import (
	"slices"
	"strings"
)

// How exposures open and close (§9). They are kept up to date as scans and advisories arrive,
// because opening days cannot be told from the present alone.

// rescan replaces what the deployment runs and opens and closes its exposures. An exposure that
// still holds keeps its days, also when the version or only its text changed.
func (d *deployment) rescan(runs []running, day int64) {
	var next []exposure
	for slot, r := range runs {
		for _, a := range r.release.pkg.advisories {
			if a.covers(r.release) {
				next = append(next, exposure{advisory: a, slot: slot})
			}
		}
	}
	slices.SortFunc(next, func(a, b exposure) int {
		return strings.Compare(a.advisory.id, b.advisory.id)
	})

	before := d.exposures // in the same order, so one pass over both finds what still holds
	for i := range next {
		e := &next[i]
		for len(before) > 0 && before[0].advisory.id < e.advisory.id {
			before = before[1:]
		}
		if len(before) > 0 && before[0].advisory == e.advisory {
			e.opened, e.fixBy = before[0].opened, before[0].fixBy
		} else {
			e.opened, e.fixBy = day, fixBy(day, e.advisory.severity)
		}
	}
	d.running, d.exposures, d.lastScan = runs, next, &day
}

// expose opens an exposure to a just published advisory if the deployment is affected.
func (d *deployment) expose(a *advisory) {
	slot, runs := d.slotOf(a.pkg)
	if !runs || !a.covers(d.running[slot].release) {
		return
	}
	at, _ := d.findExposure(a.id)
	d.exposures = slices.Insert(d.exposures, at, exposure{
		advisory: a, slot: slot, opened: a.published, fixBy: fixBy(a.published, a.severity),
	})
}

// findExposure returns the position of the advisory among the exposures, or the one it would
// have.
func (d *deployment) findExposure(advisoryID string) (int, bool) {
	return slices.BinarySearchFunc(d.exposures, advisoryID, func(e exposure, id string) int {
		return strings.Compare(e.advisory.id, id)
	})
}

// weight is the exposure's weight on a day not before the advisory's flag.
func (d *deployment) weight(e *exposure, day int64) int64 {
	return weight(d.criticality, e.advisory.severity, e.advisory.exploitedDay != nil,
		isOverdue(e.fixBy, day))
}
