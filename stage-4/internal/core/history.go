package core

import (
	"cmp"
	"math"
	"slices"
)

// What was so on earlier days, as it is known now and as it was known then.

// moment is a point in the quarter. Requests are ordered by their days, and those of one day by
// the order in which the service accepted them; a scan that comes late so stands before requests
// that were accepted long ago (stage 4, "Exposures over time").
type moment struct {
	day   int64
	order int64 // counts accepted changes
}

// never is the end of what has not ended.
var never = moment{math.MaxInt64, math.MaxInt64}

func (m moment) compare(n moment) int {
	return cmp.Or(cmp.Compare(m.day, n.day), cmp.Compare(m.order, n.order))
}

func (m moment) before(n moment) bool { return m.compare(n) < 0 }

// reading is what a read asks for: the end of a day, as the service knew it at the end of
// another day that is not before it.
//
// Every request but a scan has a day that is not below any accepted before it. So what was
// accepted by the end of the day known is, on the day read, all but two kinds of things: scans
// that came late and flags that say since when. These, and what late scans made of the
// exposures, therefore carry the highest day there was when they were accepted.
type reading struct{ day, known int64 }

// now is the end of the highest day, with all that is known.
func (s *state) now() reading { return reading{s.day, s.day} }

// settings are what a reset and changes set, from a day on.
type settings struct {
	day         int64
	criticality int
	windows     []int // as given
}

// scan is what the deployment runs from a moment on.
type scan struct {
	from    moment
	known   int64     // the highest day when it was accepted
	running []running // in package order
}

// closing is exposures of one deployment that opened at one moment and closed at another: they
// were open at the end of every day from opened up to, but not including, closed. Where all of
// 600 exposures come and go with each scan, a quarter has 16 million of them, so there are only
// four bytes for each: the number of its advisory.
//
// Those that opened and closed on one day were never there at the end of one, but a late scan
// needs them to tell what opened when.
type closing struct {
	times
	advisories []int32
}

// times are when an exposure opened and closed.
type times struct {
	opened, closed moment
	known          int64 // the highest day when it became known that it opened then
}

// past is the closings of a deployment, in the order they closed.
type past struct {
	closings []closing
	// opened has, for every closingsAtOnce of them, the earliest day on which one opened. Each
	// amendment can close an exposure of every deployment, and few of many thousand closings
	// tell of any one day, so a read passes over the others in steps.
	opened []int64
}

const closingsAtOnce = 16

func (p *past) add(c closing) {
	if len(p.closings)%closingsAtOnce == 0 {
		p.opened = append(p.opened, c.opened.day)
	}
	last := &p.opened[len(p.opened)-1]
	*last = min(*last, c.opened.day)
	p.closings = append(p.closings, c)
}

// cut drops all but the first n.
func (p *past) cut(n int) {
	whole := n - n%closingsAtOnce
	rest := p.closings[whole:n]
	p.closings, p.opened = p.closings[:whole], p.opened[:whole/closingsAtOnce]
	for _, c := range rest {
		p.add(c)
	}
}

// eachOn calls visit with the closings of what was open at the end of a day.
func (p *past) eachOn(day int64, visit func(c *closing)) {
	for i := countUpTo(p.closings, func(c *closing) int64 { return c.closed.day }, day); i < len(p.closings); i++ {
		if i%closingsAtOnce == 0 && p.opened[i/closingsAtOnce] > day {
			i += closingsAtOnce - 1
		} else if c := &p.closings[i]; c.opened.day <= day {
			visit(c)
		}
	}
}

// revised is what a late scan has shown to be otherwise: exposures as they were known before the
// day until.
type revised struct {
	closing
	until int64
}

// latest returns the last of the entries whose day is not after the given one. The entries are
// in the order of their days.
func latest[T any](entries []T, dayOf func(*T) int64, day int64) (T, bool) {
	after := countUpTo(entries, dayOf, day)
	if after == 0 {
		var none T
		return none, false
	}
	return entries[after-1], true
}

// countUpTo returns how many of the entries have a day that is not after the given one.
func countUpTo[T any](entries []T, dayOf func(*T) int64, day int64) int {
	n, _ := slices.BinarySearchFunc(entries, day, func(e T, day int64) int {
		if dayOf(&e) <= day {
			return -1
		}
		return 1
	})
	return n
}

func (s *settings) onDay() int64 { return s.day }
func (s *scan) onDay() int64     { return s.from.day }
func (t *terms) onDay() int64    { return t.from.day }

// settingsOn returns the criticality and windows at the end of a day. There always are some:
// the reset's hold from day 0.
func (d *deployment) settingsOn(day int64) settings {
	found, _ := latest(d.settings, (*settings).onDay, day)
	return found
}

// scanFor returns the scan that tells what the deployment ran; false when there was none.
func (d *deployment) scanFor(r reading) (scan, bool) {
	for i := countUpTo(d.scans, (*scan).onDay, r.day) - 1; i >= 0; i-- {
		if d.scans[i].known <= r.known {
			return d.scans[i], true
		}
	}
	return scan{}, false
}

// running returns what the deployment runs now.
func (d *deployment) running() []running {
	if len(d.scans) == 0 {
		return nil
	}
	return d.scans[len(d.scans)-1].running
}

// eachOpen calls visit with every exposure that a reading shows, in no order.
func (s *state) eachOpen(d *deployment, r reading, visit func(a *advisory, opened int64)) {
	for i := range d.exposures {
		if e := &d.exposures[i]; e.opened.day <= r.day && e.known <= r.known {
			visit(e.advisory, e.opened.day)
		}
	}
	group := func(c *closing) {
		if c.known <= r.known {
			for _, number := range c.advisories {
				visit(s.published[number], c.opened.day)
			}
		}
	}
	d.past.eachOn(r.day, group)
	for i := len(d.revised) - 1; i >= 0 && d.revised[i].until > r.known; i-- {
		if c := &d.revised[i].closing; c.opened.day <= r.day && r.day < c.closed.day {
			group(c)
		}
	}
}

// acceptedOn returns the last day of the acceptances that cover an exposure on a day, or -1.
func (d *deployment) acceptedOn(a *advisory, day int64) int64 {
	last := int64(-1)
	if len(d.accepted) == 0 { // spares most summaries 180,000 searches
		return last
	}
	for _, p := range d.accepted[a.number] {
		if p.from <= day && day <= p.until {
			last = max(last, p.until)
		}
	}
	return last
}

// lastAccepted returns the last day of all acceptances of an exposure, or -1.
func (d *deployment) lastAccepted(a *advisory) int64 {
	last := int64(-1)
	for _, p := range d.accepted[a.number] {
		last = max(last, p.until)
	}
	return last
}
