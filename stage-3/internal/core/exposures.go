package core

import (
	"slices"
	"strings"

	"exposure/internal/version"
)

// How exposures open and close (§9). They are kept up to date as scans and advisories arrive,
// because opening days cannot be told from the present alone.

// rescan replaces what the deployment runs and opens and closes its exposures. An exposure that
// still holds keeps its days, also when the version or only its text changed.
func (d *deployment) rescan(runs []running, day int64) {
	var next, ended []exposure
	for slot, r := range runs {
		for _, a := range r.release.pkg.advisories {
			if a.covers(r.release) {
				next = append(next, exposure{advisory: a, slot: slot})
			}
		}
	}
	sortByAdvisory(next)

	before := d.exposures // in the same order, so one pass over both finds what still holds
	for i := range next {
		e := &next[i]
		for len(before) > 0 && before[0].advisory.id < e.advisory.id {
			ended, before = append(ended, before[0]), before[1:]
		}
		if len(before) > 0 && before[0].advisory == e.advisory {
			e.opened, e.fixBy = before[0].opened, before[0].fixBy
			before = before[1:]
		} else {
			e.opened, e.fixBy = day, fixBy(day, e.advisory.severity)
		}
	}
	d.close(append(ended, before...), day)
	d.exposures = next
	d.scans = put(d.scans, (*scan).from, scan{day, runs})
}

func sortByAdvisory(exposures []exposure) {
	slices.SortFunc(exposures, func(a, b exposure) int {
		return strings.Compare(a.advisory.id, b.advisory.id)
	})
}

// expose opens an exposure to a just published advisory if the deployment is affected.
func (d *deployment) expose(a *advisory) {
	runs := d.running()
	slot, affected := slotOf(runs, a.pkg)
	if !affected || !a.covers(runs[slot].release) {
		return
	}
	at, _ := findExposure(d.exposures, a.id)
	d.exposures = slices.Insert(d.exposures, at, exposure{
		advisory: a, slot: slot, opened: a.published, fixBy: fixBy(a.published, a.severity),
	})
}

// findExposure returns the position of the advisory among the exposures, or the one it would
// have.
func findExposure(exposures []exposure, advisoryID string) (int, bool) {
	return slices.BinarySearchFunc(exposures, advisoryID, func(e exposure, id string) int {
		return strings.Compare(e.advisory.id, id)
	})
}

// exposuresOn returns the exposures to packages of an ecosystem, or of every one for "", that
// were open at the end of a day, when the deployment ran the given packages.
func (s *state) exposuresOn(d *deployment, day int64, runs []running, only version.Ecosystem) []exposure {
	if day == s.day && only == "" {
		return d.exposures
	}
	var open []exposure
	s.eachOpen(d, day, func(a *advisory, opened int64) {
		if only != "" && a.pkg.ecosystem != only {
			return
		}
		slot, _ := slotOf(runs, a.pkg) // it runs the package, or it would not be exposed
		open = append(open, exposure{a, slot, opened, fixBy(opened, a.severity)})
	})
	sortByAdvisory(open)
	return open
}

// exploitedBy tells whether the advisory was flagged on the day or before.
func (a *advisory) exploitedBy(day int64) bool {
	return a.exploitedDay != nil && *a.exploitedDay <= day
}
