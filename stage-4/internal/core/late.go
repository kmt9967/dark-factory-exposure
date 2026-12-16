package core

import (
	"cmp"
	"slices"
)

// Scans that come late (stage 4, "Late scans"). Such a scan tells what the deployment ran until
// its next scan. From that one on the same exposures hold as before, but one that holds there
// may now have opened on another day.

// rewriting is the work on one late scan. Its memory is used again for the next, because an
// import can repeat a whole quarter of them.
type rewriting struct {
	from, until moment     // what the scan tells about: up to the next one, or to never
	about       []affected // the advisories for which it makes a difference
	place       []int32    // by advisory.number: 1 + the index in about, or 0
	old         []period   // the exposures to them that touch the time from from to until
	new         []period   // what takes their place
	group       []int32    // memory of grouped
}

// affected is an advisory for which a late scan makes a difference.
type affected struct {
	advisory *advisory
	runs     *release // the release of its package that the scan reports, nil for none
	first    int32    // 1 + the index in rewriting.old of one of its exposures, 0 for none
}

// period is one exposure from its opening to its closing, which is never while it is open.
type period struct {
	times
	number int32 // the advisory's
	next   int32 // 1 + the index in rewriting.old of another one to the same advisory
	stays  bool
}

// rewrite makes the exposures what they are with the scan at an index of d.scans, after which
// other changes were accepted already.
func (s *state) rewrite(d *deployment, index int) {
	w := &s.rewriting
	*w = rewriting{from: d.scans[index].from, until: never,
		about: w.about[:0], place: resized(w.place, len(s.published)), old: w.old[:0], new: w.new[:0], group: w.group}
	clear(w.place)
	if index+1 < len(d.scans) {
		w.until = d.scans[index+1].from
	}
	var before []running
	if index > 0 {
		before = d.scans[index-1].running
	}
	eachDifference(before, d.scans[index].running, func(p *pkg, was, is *release) {
		for _, a := range p.advisories {
			if !a.coversAlike(was, is) {
				w.about = append(w.about, affected{advisory: a, runs: is})
				w.place[a.number] = int32(len(w.about))
			}
		}
	})
	if len(w.about) > 0 {
		w.take(d)
		for i := range w.about {
			w.renew(&w.about[i], s.day)
		}
		s.keep(d, w)
	}
	if w.until == never { // the packages may have other places now
		runs := d.running()
		for i := range d.exposures {
			d.exposures[i].slot, _ = slotOf(runs, d.exposures[i].advisory.pkg)
		}
	}
}

// eachDifference calls visit with every package of which two scans report different releases; nil
// is none.
func eachDifference(before, after []running, visit func(p *pkg, was, is *release)) {
	for len(before) > 0 || len(after) > 0 {
		var was, is *release
		if len(after) == 0 || len(before) > 0 && before[0].release.pkg.index <= after[0].release.pkg.index {
			was = before[0].release
		}
		if len(before) == 0 || len(after) > 0 && after[0].release.pkg.index <= before[0].release.pkg.index {
			is = after[0].release
		}
		p := (*pkg)(nil)
		if was != nil {
			p, before = was.pkg, before[1:]
		}
		if is != nil {
			p, after = is.pkg, after[1:]
		}
		if was != is {
			visit(p, was, is)
		}
	}
}

// take moves the exposures that the scan may change from the deployment to w.old: those that
// held at some moment from w.from up to and including w.until.
func (w *rewriting) take(d *deployment) {
	taken := func(number int32, at times) bool {
		i := w.place[number]
		if i == 0 {
			return false
		}
		one := &w.about[i-1]
		w.old = append(w.old, period{times: at, number: number, next: one.first})
		one.first = int32(len(w.old))
		return true
	}
	d.exposures = slices.DeleteFunc(d.exposures, func(e exposure) bool {
		return !w.until.before(e.opened) && taken(e.advisory.number, times{e.opened, never, e.known})
	})
	closings := d.past.closings
	for i := len(closings) - 1; i >= 0 && w.from.before(closings[i].closed); i-- {
		if c := &closings[i]; !w.until.before(c.opened) {
			c.advisories = slices.DeleteFunc(c.advisories, func(number int32) bool {
				return taken(number, c.times)
			})
		}
	}
}

// renew finds the exposures to one advisory that take the place of those in w.old, with day the
// highest one now.
func (w *rewriting) renew(one *affected, day int64) {
	// An exposure that held when the scan's time begins may go on in it, and the one that holds
	// when that time ends may have begun in it.
	var goesOn, holdsAfter *period
	for i := one.first; i != 0; i = w.old[i-1].next {
		p := &w.old[i-1]
		if p.opened.before(w.from) {
			goesOn = p
		}
		if w.until.before(p.closed) {
			holdsAfter = p
		}
	}
	add := func(opened, closed moment) {
		p := period{times: times{opened, closed, day}, number: one.advisory.number}
		for i := one.first; i != 0; i = w.old[i-1].next {
			// Reads tell only days, so one with the same days is nothing new.
			if was := &w.old[i-1]; !was.stays && was.opened.day == opened.day && was.closed.day == closed.day {
				was.stays, p.known = true, was.known
				break
			}
		}
		w.new = append(w.new, p)
	}
	one.advisory.eachCovered(one.runs, w.from, w.until, func(opened, closed moment) {
		if goesOn != nil {
			if opened == w.from {
				opened = goesOn.opened
			} else {
				add(goesOn.opened, w.from)
			}
			goesOn = nil
		}
		if holdsAfter != nil && closed == w.until {
			closed, holdsAfter = holdsAfter.closed, nil
		}
		add(opened, closed)
	})
	if goesOn != nil {
		add(goesOn.opened, w.from)
	}
	if holdsAfter != nil {
		add(w.until, holdsAfter.closed)
	}
}

// keep gives the deployment the new exposures, and the old ones that were known otherwise before
// this day.
func (s *state) keep(d *deployment, w *rewriting) {
	runs := d.running()
	w.new = slices.DeleteFunc(w.new, func(p period) bool {
		if p.closed != never {
			return false
		}
		a := s.published[p.number]
		slot, _ := slotOf(runs, a.pkg)
		d.exposures = append(d.exposures, exposure{a, slot, p.opened, p.known})
		return true
	})
	sortByAdvisory(d.exposures)

	closings := d.past.closings
	after := len(closings)
	for after > 0 && w.from.before(closings[after-1].closed) {
		after--
	}
	groups := append(w.grouped(w.new), closings[after:]...)
	slices.SortFunc(groups, func(a, b closing) int { return a.order(b.times) })
	d.past.cut(after)
	for i := range groups {
		switch c := &groups[i]; {
		case len(c.advisories) == 0:
		case i+1 < len(groups) && groups[i+1].times == c.times:
			groups[i+1].advisories = append(groups[i+1].advisories, c.advisories...)
		default:
			d.past.add(*c)
		}
	}

	w.old = slices.DeleteFunc(w.old, func(p period) bool {
		return p.stays || p.known == s.day || p.opened.day == p.closed.day
	})
	for _, c := range w.grouped(w.old) {
		d.revised = append(d.revised, revised{c, s.day})
	}
}

// order puts closings in the order of the moments they closed. Two that are equal in it can be
// one.
func (t times) order(o times) int {
	return cmp.Or(t.closed.compare(o.closed), t.opened.compare(o.opened), cmp.Compare(t.known, o.known))
}

// grouped puts periods of the same times together.
func (w *rewriting) grouped(periods []period) []closing {
	w.group = resized(w.group, len(periods))
	found := map[times]int32{}
	var groups []closing
	var sizes []int
	at := int32(0)
	for i := range periods {
		if p := &periods[i]; i == 0 || p.times != periods[i-1].times { // mostly they are the same
			known := false
			if at, known = found[p.times]; !known {
				at = int32(len(groups))
				found[p.times] = at
				groups, sizes = append(groups, closing{times: p.times}), append(sizes, 0)
			}
		}
		w.group[i] = at
		sizes[at]++
	}
	numbers := make([]int32, len(periods))
	for i, n := range sizes {
		groups[i].advisories, numbers = numbers[:0:n], numbers[n:]
	}
	for i := range periods {
		g := &groups[w.group[i]]
		g.advisories = append(g.advisories, periods[i].number)
	}
	return groups
}
