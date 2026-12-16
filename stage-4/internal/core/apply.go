package core

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"exposure/internal/core/journal"
	"exposure/internal/version"
)

// apply makes a record part of the state. It is the only way the state changes, for a request
// being answered just as for a restart and an import, so all three lead to the same state. Its
// errors mean that the record does not belong to this state: never after a decision, only with
// a journal this service did not write. The place is the record's in the journal.
func (s *state) apply(r *record, at journal.Place) error {
	if r.Event != nil {
		if err := s.applyEvent(r.Event); err != nil {
			return err
		}
	}
	if r.Key != "" {
		a := answer{status: r.Status, body: at.Tail(len(r.Body)), pieces: r.Pieces}
		if copy(a.fingerprint[:], r.Fingerprint) != len(a.fingerprint) {
			return fmt.Errorf("the answer to key %q has no fingerprint", r.Key)
		}
		s.answers[answerKey{r.Caller, r.Key}] = a
	}
	return nil
}

func (s *state) applyEvent(e *event) error {
	if e.Plan == nil {
		s.planFleet = nil
	}
	switch {
	case e.Reset != nil:
		return s.applyReset(e.Reset)
	case e.Release != nil:
		return s.applyRelease(e.Release, s.next(e.Release.Day))
	case e.Advisory != nil:
		return s.applyAdvisory(e.Advisory, s.next(e.Advisory.Day))
	case e.Amend != nil:
		return s.applyAmend(e.Amend, s.next(e.Amend.Day))
	case e.Withdraw != nil:
		return s.applyWithdraw(e.Withdraw, s.next(e.Withdraw.Day))
	case e.Exploited != nil:
		return s.applyExploited(e.Exploited, s.next(e.Exploited.Day))
	case e.Accept != nil:
		return s.applyAccept(e.Accept, s.next(e.Accept.Day))
	case e.Scan != nil:
		return s.applyScan(e.Scan, s.next(e.Scan.Day))
	case e.Change != nil:
		return s.applyChange(e.Change, s.next(e.Change.Day))
	case e.Token != nil:
		s.next(e.Token.Day)
		return s.grant(&e.Token.tokenGrant)
	case e.Plan != nil:
		return s.applyPlan(e.Plan, s.next(e.Plan.Day))
	case e.Yank != nil:
		s.next(e.Yank.Day)
		return s.applyYank(e.Yank)
	case e.Freeze != nil:
		s.next(e.Freeze.Day)
		return s.applyFreeze(e.Freeze)
	case e.Floor != nil:
		s.floor, s.pastKnown = e.Floor.Day, true
		return nil
	case e.Mark != nil:
		s.mark, s.scansKnown = e.Mark.Day, true
		return nil
	default:
		return errors.New("an event of no known kind")
	}
}

// next returns the moment of a change of a day that is accepted now.
func (s *state) next(day int64) moment {
	s.day = max(s.day, day)
	s.changes++
	return moment{day, s.changes}
}

// applyReset fills an empty state. A reset replaces everything, so it starts from newState.
func (s *state) applyReset(e *resetEvent) error {
	for i := range e.Tokens {
		if id, ok := e.Tokens[i].Caller.team(); ok {
			s.teams[id] = len(s.teams)
		}
		if err := s.grant(&e.Tokens[i]); err != nil {
			return err
		}
	}
	for _, d := range e.Deployments {
		if _, ok := s.teams[d.Team]; !ok {
			return fmt.Errorf("deployment %q has no team", d.ID)
		}
		s.deployments = append(s.deployments, &deployment{
			id: d.ID, team: d.Team,
			settings: []settings{{criticality: d.Criticality, windows: d.Windows}},
		})
	}
	slices.SortFunc(s.deployments, func(a, b *deployment) int { return cmp.Compare(a.id, b.id) })
	s.pastKnown, s.scansKnown = e.Past, e.Late
	return nil
}

// grant gives a caller its token and ends the one it had.
func (s *state) grant(g *tokenGrant) error {
	var hash tokenHash
	if len(g.Hash) != len(hash) {
		return fmt.Errorf("the token of %q has no hash", g.Caller)
	}
	copy(hash[:], g.Hash)
	if old, ok := s.current[g.Caller]; ok {
		delete(s.holders, old)
	}
	s.holders[hash] = g.Caller
	s.current[g.Caller] = hash
	s.used[hash] = struct{}{}
	return nil
}

// pkg returns the package, new or known.
func (s *state) pkg(name pkgName) *pkg {
	at, known := s.findPackage(name)
	if !known {
		s.packages = slices.Insert(s.packages, at, &pkg{pkgName: name})
		for i := at; i < len(s.packages); i++ {
			s.packages[i].index = i
		}
		for _, p := range s.packages { // their requirements name packages by index
			p.forPlanner = nil
		}
	}
	return s.packages[at]
}

func (s *state) applyRelease(e *releaseEvent, at moment) error {
	name, err := e.name()
	if err != nil {
		return err
	}
	v, err := version.Parse(name.ecosystem, e.Version)
	if err != nil {
		return fmt.Errorf("release of %s: %w", name, err)
	}
	p := s.pkg(name)
	place, released := p.findRelease(v)
	if released {
		return fmt.Errorf("%s %s is released twice", name, v)
	}
	r := &release{pkg: p, version: v, number: len(s.released), day: at.day}
	p.releases = slices.Insert(p.releases, place, r)
	for i := place; i < len(p.releases); i++ {
		p.releases[i].index = i
	}
	for _, a := range p.advisories {
		a.makeRoom(r)
	}
	for _, q := range p.requiredBy {
		q.inside.makeRoom(q.wants, r)
		q.holder.pkg.forPlanner = nil
	}
	p.forPlanner = nil
	s.released = append(s.released, r)
	for _, entry := range e.Requires {
		wants, err := parseRange(name.ecosystem, entry.Range)
		if err != nil {
			return fmt.Errorf("%s %s requires %q: %w", name, v, entry.Package, err)
		}
		r.require(s.pkg(pkgName{name.ecosystem, entry.Package}), wants)
	}
	return nil
}

func (s *state) applyAdvisory(e *advisoryEvent, at moment) error {
	if s.advisory(e.ID) != nil {
		return fmt.Errorf("advisory %q is published twice", e.ID)
	}
	name, err := e.name()
	if err != nil {
		return err
	}
	ranges, err := parseRanges(name.ecosystem, e.Ranges)
	if err != nil {
		return fmt.Errorf("advisory %q: %w", e.ID, err)
	}
	p := s.pkg(name)
	a := &advisory{
		id: e.ID, pkg: p, number: int32(len(s.published)), likelihood: e.Likelihood, published: at.day,
		terms: []terms{{from: at, ranges: ranges, stretches: p.stretchesOf(ranges), severity: e.Severity}},
	}
	i, _ := findAdvisory(p.advisories, a.id)
	p.advisories = slices.Insert(p.advisories, i, a)
	for ; i < len(p.advisories); i++ {
		p.advisories[i].index = i
	}
	i, _ = findAdvisory(s.advisories, a.id)
	s.advisories = slices.Insert(s.advisories, i, a)
	for ; i < len(s.advisories); i++ {
		s.advisories[i].place = i
	}
	s.published = append(s.published, a)
	s.review(a, at)
	return nil
}

func (s *state) applyAmend(e *amendEvent, at moment) error {
	a := s.advisory(e.Advisory)
	if a == nil {
		return fmt.Errorf("unknown advisory %q", e.Advisory)
	}
	next := *a.current()
	next.from = at
	if e.Severity != nil {
		next.severity = *e.Severity
	}
	if len(e.Ranges) > 0 {
		var err error
		if next.ranges, err = parseRanges(a.pkg.ecosystem, e.Ranges); err != nil {
			return fmt.Errorf("an amendment of %q: %w", a.id, err)
		}
	}
	next.stretches = a.pkg.stretchesOf(next.ranges) // its own: makeRoom changes them in place
	a.terms = append(a.terms, next)
	a.amended = &at.day
	s.review(a, at)
	return nil
}

func (s *state) applyWithdraw(e *withdrawEvent, at moment) error {
	a := s.advisory(e.Advisory)
	if a == nil {
		return fmt.Errorf("unknown advisory %q", e.Advisory)
	}
	next := *a.current()
	next.from, next.withdrawn, next.stretches = at, true, nil
	a.terms = append(a.terms, next)
	s.review(a, at)
	return nil
}

// review follows an advisory that was just published or revised.
func (s *state) review(a *advisory, at moment) {
	a.pkg.forPlanner = nil
	for _, d := range s.deployments {
		d.review(a, at)
	}
}

func (s *state) applyExploited(e *exploitedEvent, at moment) error {
	a := s.advisory(e.Advisory)
	if a == nil {
		return fmt.Errorf("unknown advisory %q", e.Advisory)
	}
	a.exploited = &exploit{since: at.day, told: at.day}
	if e.Since != nil {
		a.exploited.since = *e.Since
	}
	a.pkg.forPlanner = nil
	return nil
}

func (s *state) applyAccept(e *acceptEvent, at moment) error {
	d, a := s.deployment(e.Deployment), s.advisory(e.Advisory)
	if d == nil || a == nil {
		return fmt.Errorf("unknown deployment %q or advisory %q", e.Deployment, e.Advisory)
	}
	if d.accepted == nil {
		d.accepted = map[int32][]span{}
	}
	d.accepted[a.number] = append(d.accepted[a.number], span{at.day, e.Until})
	return nil
}

func (s *state) applyPlan(e *planEvent, at moment) error {
	s.planned[at.day] = struct{}{}
	s.pastPlans[weekday(at.day)]++
	s.pastSlots[weekday(at.day)] += int64(e.Slots)
	return s.remember(at.day, e.Moves)
}

func (s *state) applyScan(e *scanEvent, at moment) error {
	d := s.deployment(e.Deployment)
	if d == nil {
		return fmt.Errorf("unknown deployment %q", e.Deployment)
	}
	var written []string
	if e.Written != "" {
		written = strings.Split(e.Written, " ")
		if len(written) != len(e.Releases) {
			return fmt.Errorf("a scan of %d packages with %d texts", len(e.Releases), len(written))
		}
	}
	// It stands after all scans of its day, and before those of later ones.
	index := countUpTo(d.scans, (*scan).onDay, at.day)
	var before []running
	if index > 0 {
		before = d.scans[index-1].running
	}
	runs := make([]running, len(e.Releases))
	for i, number := range e.Releases {
		r, err := s.releaseNumber(number)
		if err != nil {
			return err
		}
		runs[i] = running{r, r.version.String()}
		if written != nil && written[i] != "" {
			runs[i].version = written[i]
		}
		if i < len(before) && runs[i].version == before[i].version {
			runs[i].version = before[i].version // the same text once, however many scans give it
		}
		if i > 0 && runs[i-1].release.pkg.index >= r.pkg.index {
			return errors.New("the packages of a scan are not in order")
		}
	}
	if slices.Equal(runs, before) {
		runs = before
	}
	d.scans = slices.Insert(d.scans, index, scan{at, s.day, runs})
	s.scanLags[min(s.day-at.day, lateDays)]++
	if at.day == s.day {
		s.rescan(d, runs, at)
	} else {
		s.rewrite(d, index)
	}
	return nil
}

func (s *state) releaseNumber(number int) (*release, error) {
	if number < 0 || number >= len(s.released) {
		return nil, fmt.Errorf("unknown release %d", number)
	}
	return s.released[number], nil
}

func (s *state) applyYank(e *yankEvent) error {
	r, err := s.releaseNumber(e.Release)
	if err != nil {
		return err
	}
	r.yanked = true
	r.pkg.forPlanner = nil
	return nil
}

func (s *state) applyFreeze(e *freezeEvent) error {
	d := s.deployment(e.Deployment)
	if d == nil {
		return fmt.Errorf("unknown deployment %q", e.Deployment)
	}
	d.freezes = append(d.freezes, span{e.From, e.Until})
	return nil
}

func (s *state) applyChange(e *changeEvent, at moment) error {
	d := s.deployment(e.Deployment)
	if d == nil {
		return fmt.Errorf("unknown deployment %q", e.Deployment)
	}
	now := d.settingsOn(at.day)
	now.day = at.day
	if e.Criticality != 0 {
		now.criticality = e.Criticality
	}
	if len(e.Windows) > 0 {
		now.windows = e.Windows
	}
	if last := &d.settings[len(d.settings)-1]; last.day == at.day {
		*last = now // only what a day ended with can be read
	} else {
		d.settings = append(d.settings, now)
	}
	return nil
}
