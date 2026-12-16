package core

import (
	"fmt"
	"slices"
	"strings"

	"exposure/internal/planner"
	"exposure/internal/wire"
)

// ruling is what a request comes to. Nothing has changed yet when it is made.
type ruling struct {
	answer   wire.Response
	caller   caller
	change   *event // what the request changes, nil when nothing
	remember bool   // whether the answer is the first one to its key
}

// propose is the planner as decide uses it; tests put other ones in its place.
type propose func(*planner.Input) []planner.Upgrade

// decide answers a request without changing anything. It makes the checks of §4 in their order:
// token, caller, path id, body, repeated key, stale day, and then what the request needs. The
// first failure is the answer, so a request that fails before the key is looked at leaves the
// key unused: a caller may correct it and send it again with the same key.
func (s *state) decide(r *wire.Request, plan propose) ruling {
	who, known := s.callerOf(r.Token)
	if !known {
		return ruling{answer: unauthenticated().response()}
	}
	if no := s.admit(who, r); no != nil {
		return ruling{answer: no.response(), caller: who}
	}
	if first, repeated := s.answers[answerKey{who, r.Key}]; repeated {
		if first.fingerprint != r.Fingerprint {
			return ruling{answer: keyReuse().response(), caller: who}
		}
		return ruling{answer: wire.Response{Status: first.status, Body: first.body}, caller: who}
	}
	change, answer, no := s.carryOut(r, plan)
	if no != nil {
		return ruling{answer: no.response(), caller: who, remember: true}
	}
	return ruling{answer: answer, caller: who, change: change, remember: true}
}

// allowed is who may make each call (§5).
var allowed = map[wire.Op]caller{
	wire.OpRelease:   feed,
	wire.OpAdvisory:  feed,
	wire.OpExploited: feed,
	wire.OpScan:      scanner,
	wire.OpChange:    ops,
	wire.OpToken:     ops,
	wire.OpPlan:      ops,
}

// admit makes the checks that come before a repeated key is recognised.
func (s *state) admit(who caller, r *wire.Request) *refusal {
	if allowed[r.Op] != who {
		return forbidden(who)
	}
	switch r.Op {
	case wire.OpExploited:
		if s.advisories[r.PathID] == nil {
			return unknownAdvisory(r.PathID)
		}
	case wire.OpScan, wire.OpChange:
		if s.deployment(r.PathID) == nil {
			return unknownDeployment(r.PathID)
		}
	}
	if r.Problem != "" || r.Key == "" {
		return refuse(422, wire.CodeValidationFailed, r.Problem)
	}
	return nil
}

// carryOut decides an admitted request that is not a repeat.
func (s *state) carryOut(r *wire.Request, plan propose) (*event, wire.Response, *refusal) {
	switch body := r.Body.(type) {
	case wire.Release:
		return s.publishRelease(body)
	case wire.Advisory:
		return s.publishAdvisory(body)
	case wire.Exploited:
		return s.flagExploited(r.PathID, body)
	case wire.Scan:
		return s.recordScan(r.PathID, body)
	case wire.Change:
		return s.changeDeployment(r.PathID, body)
	case wire.Token:
		return s.giveToken(body)
	case wire.Plan:
		return s.makePlan(body, plan)
	default: // only a mistake in the server can get here
		return nil, wire.Response{}, refuse(500, wire.CodeInternal,
			fmt.Sprintf("a body of type %T", r.Body))
	}
}

// onTime refuses a day before the highest accepted one (§3).
func (s *state) onTime(day int64) *refusal {
	if day < s.day {
		return staleTime(day, s.day)
	}
	return nil
}

func (s *state) publishRelease(b wire.Release) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	if p := s.packages[b.Package]; p != nil {
		if _, released := p.findRelease(b.Version); released {
			return nil, wire.Response{}, alreadyReleased(b.Package, b.Version)
		}
	}
	change := &event{Release: &releaseEvent{Package: b.Package, Version: b.Version, Day: b.Day}}
	return change, wire.JSON(201, wire.ReleaseBody{Release: wire.ReleaseView{
		Package: b.Package, Version: b.Version.String(), Day: b.Day,
	}}), nil
}

func (s *state) publishAdvisory(b wire.Advisory) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	if s.advisories[b.ID] != nil {
		return nil, wire.Response{}, alreadyExists(b.ID)
	}
	change := &event{Advisory: &advisoryEvent{
		ID: b.ID, Package: b.Package, Ranges: b.Ranges, Severity: b.Severity,
		Likelihood: b.Likelihood, Day: b.Day,
	}}
	return change, wire.JSON(201, wire.AdvisoryBody{Advisory: advisoryView(b.ID, b.Package,
		b.Ranges, b.Severity, b.Likelihood, b.Day, nil)}), nil
}

func (s *state) flagExploited(id string, b wire.Exploited) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	a := s.advisories[id]
	if a.exploitedDay != nil {
		return nil, wire.Response{}, alreadyExploited(a)
	}
	view := a.view()
	view.ExploitedDay = &b.Day
	return &event{Exploited: &exploitedEvent{Advisory: id, Day: b.Day}},
		wire.JSON(200, wire.AdvisoryBody{Advisory: view}), nil
}

func (s *state) recordScan(id string, b wire.Scan) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	packages := slices.Clone(b.Packages)
	slices.SortFunc(packages, func(a, b wire.PackageVersion) int {
		return strings.Compare(a.Package, b.Package)
	})
	releases := make([]int, len(packages))
	views := make([]wire.RunningView, len(packages))
	for i, entry := range packages {
		p := s.packages[entry.Package]
		if p == nil {
			return nil, wire.Response{}, unknownRelease(entry.Package, entry.Version)
		}
		at, released := p.findRelease(entry.Version)
		if !released {
			return nil, wire.Response{}, unknownRelease(entry.Package, entry.Version)
		}
		releases[i] = p.releases[at].number
		views[i] = wire.RunningView{Package: entry.Package, Version: entry.Version.String()}
	}

	view := s.deployment(id).view()
	view.LastScanDay = &b.Day
	view.Packages = views
	return &event{Scan: &scanEvent{Deployment: id, Day: b.Day, Releases: releases}},
		wire.JSON(200, wire.DeploymentBody{Deployment: view}), nil
}

func (s *state) changeDeployment(id string, b wire.Change) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	change := &changeEvent{Deployment: id, Day: b.Day, Windows: b.Windows}
	view := s.deployment(id).view()
	if b.Criticality != nil {
		change.Criticality = *b.Criticality
		view.Criticality = *b.Criticality
	}
	if len(b.Windows) > 0 {
		view.Windows = b.Windows
	}
	return &event{Change: change}, wire.JSON(200, wire.DeploymentBody{Deployment: view}), nil
}

func (s *state) giveToken(b wire.Token) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	who := caller(b.Role)
	if b.TeamID != "" {
		if _, known := s.teams[b.TeamID]; !known {
			return nil, wire.Response{}, unknownTeam(b.TeamID)
		}
		who = teamCaller(b.TeamID)
	}
	hash := hashToken(b.Token)
	if _, taken := s.used[hash]; taken {
		return nil, wire.Response{}, tokenTaken()
	}
	grant := tokenGrant{Caller: who, Hash: hash[:]}
	return &event{Token: &tokenEvent{tokenGrant: grant, Day: b.Day}},
		wire.JSON(200, wire.TokenBody{Token: wire.TokenView{
			TeamID: b.TeamID, Role: b.Role, Day: b.Day,
		}}), nil
}

func (s *state) makePlan(b wire.Plan, plan propose) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	if _, planned := s.planned[b.Day]; planned {
		return nil, wire.Response{}, alreadyPlanned(b.Day)
	}
	upgrades := s.upgrades(b.Day, b.Slots, plan)
	views := make([]wire.UpgradeView, len(upgrades))
	for i, u := range upgrades {
		views[i] = wire.UpgradeView{
			DeploymentID: u.Deployment, Package: u.Package, Version: u.Version.String(),
		}
	}
	return &event{Plan: &planEvent{Day: b.Day, Slots: b.Slots, Upgrades: upgrades}},
		wire.JSON(201, wire.PlanBody{Plan: wire.PlanView{
			Day: b.Day, Slots: b.Slots, Upgrades: views,
		}}), nil
}
