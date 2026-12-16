package core

import (
	"cmp"
	"slices"
)

// What a deployment was on earlier days. A day is told by its last request, so each kind of
// entry is kept once for a day, and what holds on a day is the latest entry up to it.

// settings are what a reset and changes set, from a day on.
type settings struct {
	day         int64
	criticality int
	windows     []int // as given
}

// scan is what the deployment runs from a day on.
type scan struct {
	day     int64
	running []running // in package order
}

// closing is exposures of one deployment that opened on one day and closed on another: they
// were open at the end of every day from opened up to, but not including, closed. Where all of
// 600 exposures come and go with each scan, a quarter has 16 million of them, so there are only
// four bytes for each: the number of its advisory.
type closing struct {
	opened, closed int64
	advisories     []int32
}

// latest returns the last of the entries whose day is not after the given one. The entries are
// in the order of their days.
func latest[T any](entries []T, dayOf func(*T) int64, day int64) (T, bool) {
	after, _ := slices.BinarySearchFunc(entries, day, func(e T, day int64) int {
		if dayOf(&e) <= day {
			return -1
		}
		return 1
	})
	if after == 0 {
		var none T
		return none, false
	}
	return entries[after-1], true
}

// put adds the entry of a day, in the place of an earlier one of the same day.
func put[T any](entries []T, dayOf func(*T) int64, e T) []T {
	if n := len(entries); n > 0 && dayOf(&entries[n-1]) == dayOf(&e) {
		entries[n-1] = e
		return entries
	}
	return append(entries, e)
}

func (s *settings) from() int64 { return s.day }
func (s *scan) from() int64     { return s.day }

// settingsOn returns the criticality and windows at the end of a day. There always are some:
// the reset's hold from day 0.
func (d *deployment) settingsOn(day int64) settings {
	found, _ := latest(d.settings, (*settings).from, day)
	return found
}

// scanOn returns the latest scan up to the end of a day; false when there was none.
func (d *deployment) scanOn(day int64) (scan, bool) { return latest(d.scans, (*scan).from, day) }

// running returns what the deployment runs now.
func (d *deployment) running() []running {
	if len(d.scans) == 0 {
		return nil
	}
	return d.scans[len(d.scans)-1].running
}

// close keeps the exposures, which end on the day, for the reads of earlier days. Those that
// opened on the same day were never there at the end of one.
func (d *deployment) close(ended []exposure, day int64) {
	ended = slices.DeleteFunc(ended, func(e exposure) bool { return e.opened == day })
	if len(ended) == 0 {
		return
	}
	slices.SortStableFunc(ended, func(a, b exposure) int { return cmp.Compare(a.opened, b.opened) })
	numbers := make([]int32, len(ended))
	from := 0
	for i := range ended {
		numbers[i] = ended[i].advisory.number
		if i+1 == len(ended) || ended[i+1].opened != ended[i].opened {
			d.closings = append(d.closings, closing{
				opened: ended[i].opened, closed: day, advisories: numbers[from : i+1 : i+1],
			})
			from = i + 1
		}
	}
}

// eachOpen calls visit with every exposure that was open at the end of the day, in no order.
func (s *state) eachOpen(d *deployment, day int64, visit func(a *advisory, opened int64)) {
	for i := range d.exposures {
		if e := &d.exposures[i]; e.opened <= day {
			visit(e.advisory, e.opened)
		}
	}
	for i := len(d.closings) - 1; i >= 0 && d.closings[i].closed > day; i-- {
		if c := &d.closings[i]; c.opened <= day {
			for _, number := range c.advisories {
				visit(s.published[number], c.opened)
			}
		}
	}
}
