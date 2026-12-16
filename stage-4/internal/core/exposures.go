package core

import (
	"cmp"
	"slices"
	"strings"

	"exposure/internal/version"
)

// How exposures open and close (§9). They are kept up to date as scans and advisories arrive,
// because opening days cannot be told from the present alone.

// rescan replaces what the deployment runs and opens and closes its exposures. An exposure that
// still holds keeps its days, also when the version or only its text changed.
func (s *state) rescan(d *deployment, runs []running, day int64) {
	m := &s.scanned
	m.slots = resized(m.slots, len(s.advisories))
	clear(m.slots)
	for slot, r := range runs {
		for _, a := range r.release.pkg.advisories {
			if a.covers(r.release) {
				m.slots[a.place] = int32(slot + 1)
			}
		}
	}

	// The exposures so far are in the same order, so one pass over both finds what still holds.
	before, next, ended := d.exposures, m.spare[:0], m.ended[:0]
	for place, slot := range m.slots {
		var was *exposure
		if len(before) > 0 && before[0].advisory.place == place {
			was, before = &before[0], before[1:]
		}
		switch {
		case slot > 0 && was != nil:
			next = append(next, exposure{was.advisory, int(slot - 1), was.opened, was.fixBy})
		case slot > 0:
			a := s.advisories[place]
			next = append(next, exposure{a, int(slot - 1), day, fixBy(day, a.severity)})
		case was != nil:
			ended = append(ended, *was)
		}
	}
	d.close(ended, day)
	d.exposures, m.spare, m.ended = next, d.exposures, ended
	d.scans = put(d.scans, (*scan).from, scan{day, runs})
}

// rescanned is memory that one rescan after the other uses. Scans are the most frequent change,
// and an import repeats a whole quarter of them.
type rescanned struct {
	slots []int32    // by advisory.place: 1 + the slot of the package it exposes, or 0
	spare []exposure // becomes the deployment's exposures, and theirs the next spare
	ended []exposure
}

func sortByAdvisory(exposures []exposure) {
	slices.SortFunc(exposures, func(a, b exposure) int {
		return cmp.Compare(a.advisory.place, b.advisory.place)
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
