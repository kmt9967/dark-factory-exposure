package core

import "exposure/internal/version"

// Advisories and how the feed revises them (stage 4, "Amendments and withdrawals").

type advisory struct {
	id         string
	pkg        *pkg
	index      int   // in pkg.advisories
	place      int   // in state.advisories
	number     int32 // in state.published
	likelihood int
	published  int64
	terms      []terms // as published, and then one for each amendment and the withdrawal
	amended    *int64  // the day of the last amendment
	exploited  *exploit
}

// terms are what an advisory says from a moment on.
type terms struct {
	from      moment
	ranges    []version.Range
	stretches []stretch // the releases in each of the ranges
	severity  int
	withdrawn bool // then it covers nothing, whatever the ranges say
}

// exploit says since when an advisory is exploited, and on which day the feed told so.
type exploit struct{ since, told int64 }

// stretch is the releases of a package from index from up to, but not including, index to.
// Releases are kept in order, so the ones inside a range are always such a stretch, and asking
// for one is a comparison of two integers rather than of versions.
type stretch struct{ from, to int }

// stretchOf returns the releases inside a range.
func (p *pkg) stretchOf(r version.Range) stretch {
	inside := stretch{0, len(p.releases)}
	if r.Introduced != nil {
		inside.from, _ = p.findRelease(*r.Introduced)
	}
	if r.Fixed != nil {
		inside.to, _ = p.findRelease(*r.Fixed)
	}
	return inside
}

func (p *pkg) stretchesOf(ranges []version.Range) []stretch {
	out := make([]stretch, len(ranges))
	for i, r := range ranges {
		out[i] = p.stretchOf(r)
	}
	return out
}

// makeRoom moves the stretch of a range for a release that was just put among the others. An end
// at the very place of the new release moves when the release is older than that bound.
func (s *stretch) makeRoom(r version.Range, added *release) {
	if r.Introduced != nil && (s.from > added.index ||
		s.from == added.index && added.version.Compare(*r.Introduced) < 0) {
		s.from++
	}
	if r.Fixed == nil || s.to > added.index ||
		s.to == added.index && added.version.Compare(*r.Fixed) < 0 {
		s.to++
	}
}

// makeRoom does the same for all that the advisory ever said.
func (a *advisory) makeRoom(added *release) {
	for t := range a.terms {
		for i := range a.terms[t].stretches {
			a.terms[t].stretches[i].makeRoom(a.terms[t].ranges[i], added)
		}
	}
}

// covers tells whether the terms apply to a release of the advisory's package (§1, rule 2).
func (t *terms) covers(r *release) bool {
	if t.withdrawn {
		return false
	}
	for _, s := range t.stretches {
		if s.from <= r.index && r.index < s.to {
			return true
		}
	}
	return false
}

// current returns what the advisory says now.
func (a *advisory) current() *terms { return &a.terms[len(a.terms)-1] }

// on returns what the advisory, published by then, said at the end of a day.
func (a *advisory) on(day int64) *terms {
	if now := a.current(); now.from.day <= day {
		return now
	}
	return &a.terms[max(0, countUpTo(a.terms, (*terms).onDay, day)-1)]
}

// eachCovered calls visit with the longest stretches of time from one moment up to another in
// which the advisory covers a release. A nil release is none.
func (a *advisory) eachCovered(r *release, from, until moment, visit func(from, until moment)) {
	if r == nil {
		return
	}
	since, covered := never, false
	for i := range a.terms {
		t := &a.terms[i]
		if !t.from.before(until) {
			break
		}
		switch covers := t.covers(r); {
		case covers && !covered:
			since, covered = t.from, true
		case !covers && covered:
			if from.before(t.from) {
				visit(later(from, since), t.from)
			}
			covered = false
		}
	}
	if covered {
		visit(later(from, since), until)
	}
}

func later(a, b moment) moment {
	if a.before(b) {
		return b
	}
	return a
}

// coversAlike tells whether the advisory never made a difference between two releases.
func (a *advisory) coversAlike(one, other *release) bool {
	for i := range a.terms {
		t := &a.terms[i]
		if (one != nil && t.covers(one)) != (other != nil && t.covers(other)) {
			return false
		}
	}
	return true
}

// exploitedFor tells whether the advisory was exploited, as a reading shows it.
func (a *advisory) exploitedFor(r reading) bool {
	return a.exploited != nil && a.exploited.since <= r.day && a.exploited.told <= r.known
}
