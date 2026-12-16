package core

import (
	"cmp"
	"slices"
	"strings"

	"exposure/internal/version"
)

// How exposures open and close now (§9). They are kept up to date as scans and advisories
// arrive, because opening days cannot be told from the present alone. See late.go for scans that
// come late.

// exposure is an open exposure of the deployment that holds it. A deployment's exposures are in
// advisory id order.
type exposure struct {
	advisory *advisory
	slot     int // index of the package in what the deployment runs
	opened   moment
	known    int64 // as in closing
}

// rescan replaces what the deployment runs and opens and closes its exposures. An exposure that
// still holds keeps its day, also when the version or only its text changed.
func (s *state) rescan(d *deployment, runs []running, at moment) {
	m := &s.scanned
	m.slots = resized(m.slots, len(s.advisories))
	clear(m.slots)
	for slot, r := range runs {
		for _, a := range r.release.pkg.advisories {
			if a.current().covers(r.release) {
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
			next = append(next, exposure{was.advisory, int(slot - 1), was.opened, was.known})
		case slot > 0:
			next = append(next, exposure{s.advisories[place], int(slot - 1), at, at.day})
		case was != nil:
			ended = append(ended, *was)
		}
	}
	d.close(ended, at)
	d.exposures, m.spare, m.ended = next, d.exposures, ended
}

// rescanned is memory that one rescan after the other uses. Scans are the most frequent change,
// and an import repeats a whole quarter of them.
type rescanned struct {
	slots []int32    // by advisory.place: 1 + the slot of the package it exposes, or 0
	spare []exposure // becomes the deployment's exposures, and theirs the next spare
	ended []exposure
}

// close keeps exposures that end at the latest moment for the reads of earlier days.
func (d *deployment) close(ended []exposure, at moment) {
	if len(ended) == 0 {
		return
	}
	order := func(a, b exposure) int {
		return cmp.Or(a.opened.compare(b.opened), cmp.Compare(a.known, b.known))
	}
	slices.SortFunc(ended, order)
	numbers := make([]int32, len(ended))
	from := 0
	for i := range ended {
		numbers[i] = ended[i].advisory.number
		if i+1 == len(ended) || order(ended[i], ended[i+1]) != 0 {
			d.closings = append(d.closings, closing{
				opened: ended[i].opened, closed: at, known: ended[i].known,
				advisories: numbers[from : i+1 : i+1],
			})
			from = i + 1
		}
	}
}

func sortByAdvisory(exposures []exposure) {
	slices.SortFunc(exposures, func(a, b exposure) int {
		return cmp.Compare(a.advisory.place, b.advisory.place)
	})
}

// review opens or closes the exposure to an advisory that was just published or revised.
func (d *deployment) review(a *advisory, at moment) {
	runs := d.running()
	slot, affected := slotOf(runs, a.pkg)
	if !affected {
		return
	}
	i, open := findExposure(d.exposures, a.id)
	switch holds := a.current().covers(runs[slot].release); {
	case holds && !open:
		d.exposures = slices.Insert(d.exposures, i, exposure{a, slot, at, at.day})
	case !holds && open:
		d.close([]exposure{d.exposures[i]}, at)
		d.exposures = slices.Delete(d.exposures, i, i+1)
	}
}

// findExposure returns the position of the advisory among the exposures, or the one it would
// have.
func findExposure(exposures []exposure, advisoryID string) (int, bool) {
	return slices.BinarySearchFunc(exposures, advisoryID, func(e exposure, id string) int {
		return strings.Compare(e.advisory.id, id)
	})
}

// exposuresFor returns the exposures to packages of an ecosystem, or of every one for "", that a
// reading shows, when the deployment ran the given packages.
func (s *state) exposuresFor(d *deployment, r reading, runs []running, only version.Ecosystem) []exposure {
	if r == s.now() && only == "" {
		return d.exposures
	}
	var open []exposure
	s.eachOpen(d, r, func(a *advisory, opened int64) {
		if only != "" && a.pkg.ecosystem != only {
			return
		}
		slot, _ := slotOf(runs, a.pkg) // it runs the package, or it would not be exposed
		open = append(open, exposure{advisory: a, slot: slot, opened: moment{day: opened}})
	})
	sortByAdvisory(open)
	return open
}
