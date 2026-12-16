package core

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// apply makes a record part of the state. It is the only way the state changes, for a request
// being answered just as for a restart and an import, so all three lead to the same state. Its
// errors mean that the record does not belong to this state: never after a decision, only with
// a journal this service did not write.
func (s *state) apply(r *record) error {
	if r.Event != nil {
		if err := s.applyEvent(r.Event); err != nil {
			return err
		}
	}
	if r.Key != "" {
		a := answer{status: r.Status, body: bytes.Clone(r.Body)}
		if copy(a.fingerprint[:], r.Fingerprint) != len(a.fingerprint) {
			return fmt.Errorf("the answer to key %q has no fingerprint", r.Key)
		}
		s.answers[answerKey{r.Caller, r.Key}] = a
	}
	return nil
}

func (s *state) applyEvent(e *event) error {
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
		return nil
	default:
		return fmt.Errorf("an event of no known kind")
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
			id: d.ID, team: d.Team, criticality: d.Criticality, windows: d.Windows,
		})
	}
	slices.SortFunc(s.deployments, func(a, b *deployment) int { return cmp.Compare(a.id, b.id) })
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

// touch returns the package, new or known, and marks the planner's view of it as out of date.
func (s *state) touch(name string) *pkg {
	p := s.packages[name]
	if p == nil {
		p = &pkg{name: name, index: len(s.packageList)}
		s.packages[name] = p
		s.packageList = append(s.packageList, p)
	}
	p.forPlanner = nil
	return p
}

func (s *state) applyRelease(e *releaseEvent) error {
	p := s.touch(e.Package)
	at, released := p.findRelease(e.Version)
	if released {
		return fmt.Errorf("%s %s is released twice", e.Package, e.Version)
	}
	p.releases = slices.Insert(p.releases, at, release{e.Version, e.Day})
	return nil
}

func (s *state) applyAdvisory(e *advisoryEvent) error {
	if s.advisories[e.ID] != nil {
		return fmt.Errorf("advisory %q is published twice", e.ID)
	}
	p := s.touch(e.Package)
	a := &advisory{
		id: e.ID, pkg: p, ranges: e.Ranges, severity: e.Severity, likelihood: e.Likelihood,
		published: e.Day,
	}
	at, _ := p.findAdvisory(a.id)
	p.advisories = slices.Insert(p.advisories, at, a)
	for i := at; i < len(p.advisories); i++ {
		p.advisories[i].index = i
	}
	s.advisories[a.id] = a
	for _, d := range s.deployments {
		d.expose(a)
	}
	return nil
}

func (s *state) applyExploited(e *exploitedEvent) error {
	a := s.advisories[e.Advisory]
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
	runs := make([]running, len(e.Packages))
	for i, entry := range e.Packages {
		p := s.packages[entry.Package]
		if p == nil {
			return fmt.Errorf("unknown package %q", entry.Package)
		}
		if _, released := p.findRelease(entry.Version); !released {
			return fmt.Errorf("%s %s is not released", entry.Package, entry.Version)
		}
		if i > 0 && strings.Compare(e.Packages[i-1].Package, entry.Package) >= 0 {
			return fmt.Errorf("the packages of a scan are not in order")
		}
		runs[i] = running{p, entry.Version}
	}
	d.rescan(runs, e.Day)
	return nil
}

func (s *state) applyChange(e *changeEvent) error {
	d := s.deployment(e.Deployment)
	if d == nil {
		return fmt.Errorf("unknown deployment %q", e.Deployment)
	}
	if e.Criticality != 0 {
		d.criticality = e.Criticality
	}
	if len(e.Windows) > 0 {
		d.windows = e.Windows
	}
	return nil
}
