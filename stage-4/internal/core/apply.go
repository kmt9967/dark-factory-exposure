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
		s.day = e.Release.Day
		return s.applyRelease(e.Release)
	case e.Advisory != nil:
		s.day = e.Advisory.Day
		return s.applyAdvisory(e.Advisory)
	case e.Exploited != nil:
		s.day = e.Exploited.Day
		return s.applyExploited(e.Exploited)
	case e.Scan != nil:
		s.day = e.Scan.Day
		return s.applyScan(e.Scan)
	case e.Change != nil:
		s.day = e.Change.Day
		return s.applyChange(e.Change)
	case e.Token != nil:
		s.day = e.Token.Day
		return s.grant(&e.Token.tokenGrant)
	case e.Plan != nil:
		s.day = e.Plan.Day
		s.planned[e.Plan.Day] = struct{}{}
		s.pastPlans[weekday(e.Plan.Day)]++
		s.pastSlots[weekday(e.Plan.Day)] += int64(e.Plan.Slots)
		return nil
	case e.Yank != nil:
		s.day = e.Yank.Day
		return s.applyYank(e.Yank)
	case e.Freeze != nil:
		s.day = e.Freeze.Day
		return s.applyFreeze(e.Freeze)
	case e.Floor != nil:
		s.floor, s.pastKnown = e.Floor.Day, true
		return nil
	default:
		return errors.New("an event of no known kind")
	}
}

// applyReset fills an empty state. A reset replaces everything, so it starts from newState.
func (s *state) applyReset(e *resetEvent) error {
	for i := range e.Tokens {
		if id, ok := e.Tokens[i].Caller.team(); ok {
			s.teams[id] = struct{}{}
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
	s.pastKnown = e.Past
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

func (s *state) applyRelease(e *releaseEvent) error {
	name, err := e.name()
	if err != nil {
		return err
	}
	v, err := version.Parse(name.ecosystem, e.Version)
	if err != nil {
		return fmt.Errorf("release of %s: %w", name, err)
	}
	p := s.pkg(name)
	at, released := p.findRelease(v)
	if released {
		return fmt.Errorf("%s %s is released twice", name, v)
	}
	r := &release{pkg: p, version: v, number: len(s.released), day: e.Day}
	p.releases = slices.Insert(p.releases, at, r)
	for i := at; i < len(p.releases); i++ {
		p.releases[i].index = i
	}
	for _, a := range p.advisories {
		for i := range a.stretches {
			a.stretches[i].makeRoom(a.ranges[i], r)
		}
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

func (s *state) applyAdvisory(e *advisoryEvent) error {
	if s.advisory(e.ID) != nil {
		return fmt.Errorf("advisory %q is published twice", e.ID)
	}
	name, err := e.name()
	if err != nil {
		return err
	}
	ranges := make([]version.Range, len(e.Ranges))
	for i, stored := range e.Ranges {
		if ranges[i], err = parseRange(name.ecosystem, stored); err != nil {
			return fmt.Errorf("advisory %q: %w", e.ID, err)
		}
	}
	p := s.pkg(name)
	a := &advisory{
		id: e.ID, pkg: p, number: int32(len(s.published)), ranges: ranges, severity: e.Severity,
		likelihood: e.Likelihood, published: e.Day,
	}
	for _, r := range ranges {
		a.stretches = append(a.stretches, p.stretchOf(r))
	}
	at, _ := findAdvisory(p.advisories, a.id)
	p.advisories = slices.Insert(p.advisories, at, a)
	for i := at; i < len(p.advisories); i++ {
		p.advisories[i].index = i
	}
	p.forPlanner = nil
	at, _ = findAdvisory(s.advisories, a.id)
	s.advisories = slices.Insert(s.advisories, at, a)
	for i := at; i < len(s.advisories); i++ {
		s.advisories[i].place = i
	}
	s.published = append(s.published, a)
	for _, d := range s.deployments {
		d.expose(a)
	}
	return nil
}

func (s *state) applyExploited(e *exploitedEvent) error {
	a := s.advisory(e.Advisory)
	if a == nil {
		return fmt.Errorf("unknown advisory %q", e.Advisory)
	}
	a.exploitedDay = &e.Day
	a.pkg.forPlanner = nil
	return nil
}

func (s *state) applyScan(e *scanEvent) error {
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
	before := d.running()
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
	s.rescan(d, runs, e.Day)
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

func (s *state) applyChange(e *changeEvent) error {
	d := s.deployment(e.Deployment)
	if d == nil {
		return fmt.Errorf("unknown deployment %q", e.Deployment)
	}
	now := d.settingsOn(e.Day)
	now.day = e.Day
	if e.Criticality != 0 {
		now.criticality = e.Criticality
	}
	if len(e.Windows) > 0 {
		now.windows = e.Windows
	}
	d.settings = put(d.settings, (*settings).from, now)
	return nil
}
