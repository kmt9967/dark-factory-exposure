package core

import (
	"fmt"
	"slices"
	"strings"

	"exposure/internal/rules"
	"exposure/internal/wire"
)

// ruling is what a request comes to. Nothing has changed yet when it is made.
type ruling struct {
	answer   wire.Response // without its body when repeats is set, and for a plan
	repeats  *answer       // the first answer to the key, when there is one to give again
	caller   caller
	change   *event // what the request changes, nil when nothing
	remember bool   // whether the answer is the first one to its key
}

// propose is the planner as decide uses it; tests put other ones in its place.
type propose func(*rules.Input) []rules.Upgrade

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
		return ruling{
			answer: wire.Response{Status: first.status}, repeats: &first, caller: who,
		}
	}
	change, answer, no := s.carryOut(who, r, plan)
	if no != nil {
		return ruling{answer: no.response(), caller: who, remember: true}
	}
	return ruling{answer: answer, caller: who, change: change, remember: true}
}

// may tells who may make each call (§5).
func (c caller) may(op wire.Op) bool {
	switch op {
	case wire.OpRelease, wire.OpYank, wire.OpAdvisory, wire.OpAmend, wire.OpWithdraw, wire.OpExploited:
		return c == feed
	case wire.OpScan:
		return c == scanner
	case wire.OpFreeze, wire.OpAccept:
		_, isTeam := c.team()
		return isTeam || c == ops
	default: // changes, tokens and plans
		return c == ops
	}
}

// admit makes the checks that come before a repeated key is recognised.
func (s *state) admit(who caller, r *wire.Request) *refusal {
	if !who.may(r.Op) {
		return forbidden(who)
	}
	switch r.Op {
	case wire.OpExploited, wire.OpAmend, wire.OpWithdraw:
		a := s.advisory(r.PathID)
		if a == nil {
			return unknownAdvisory(r.PathID)
		}
		// How a version is written depends on the advisory, so wire could not judge the ranges.
		if b, ok := r.Body.(wire.Amendment); ok && r.Problem == "" {
			if _, err := wire.ParseRanges(a.pkg.ecosystem, b.Ranges); err != nil {
				return refuse(422, wire.CodeValidationFailed, err.Error())
			}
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
func (s *state) carryOut(who caller, r *wire.Request, plan propose) (*event, wire.Response, *refusal) {
	switch body := r.Body.(type) {
	case wire.Release:
		return s.publishRelease(body)
	case wire.Advisory:
		return s.publishAdvisory(body)
	case wire.Amendment:
		return s.amendAdvisory(r.PathID, body)
	case wire.Withdrawal:
		return s.withdrawAdvisory(r.PathID, body)
	case wire.Exploited:
		return s.flagExploited(r.PathID, body)
	case wire.Acceptance:
		return s.acceptRisk(who, body)
	case wire.Scan:
		return s.recordScan(r.PathID, body)
	case wire.Change:
		return s.changeDeployment(r.PathID, body)
	case wire.Token:
		return s.giveToken(body)
	case wire.Plan:
		return s.makePlan(body, plan)
	case wire.Yank:
		return s.yankRelease(body)
	case wire.Freeze:
		return s.freezeDeployment(who, body)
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
	name := pkgName{b.Ecosystem, b.Package}
	if r := s.release(name, b.Version); r != nil {
		return nil, wire.Response{}, alreadyReleased(r)
	}
	version := b.Version.String()
	change := &event{Release: &releaseEvent{
		packageRef: refTo(name), Version: version, Day: b.Day,
	}}
	for _, r := range b.Requires {
		change.Release.Requires = append(change.Release.Requires, requireEntry{r.Package, storedRange(r.Range)})
	}
	return change, wire.JSON(201, wire.ReleaseBody{Release: wire.ReleaseView{
		Ecosystem: b.Ecosystem, Package: b.Package, Version: version, Day: b.Day,
		Requires: wire.Requirements(b.Requires),
	}}), nil
}

func (s *state) publishAdvisory(b wire.Advisory) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	if s.advisory(b.ID) != nil {
		return nil, wire.Response{}, alreadyExists(b.ID)
	}
	name := pkgName{b.Ecosystem, b.Package}
	change := &event{Advisory: &advisoryEvent{
		ID: b.ID, packageRef: refTo(name), Ranges: storedRanges(b.Ranges), Severity: b.Severity,
		Likelihood: b.Likelihood, Day: b.Day,
	}}
	return change, wire.JSON(201, wire.AdvisoryBody{Advisory: wire.AdvisoryView{
		ID: b.ID, Ecosystem: b.Ecosystem, Package: b.Package, Ranges: wire.Ranges(b.Ranges),
		Severity: b.Severity, Likelihood: b.Likelihood, PublishedDay: b.Day,
	}}), nil
}

// revisable returns an advisory that exists, unless it was withdrawn or the day is stale.
func (s *state) revisable(id string, day int64) (*advisory, *refusal) {
	if no := s.onTime(day); no != nil {
		return nil, no
	}
	a := s.advisory(id)
	if a.current().withdrawn {
		return nil, alreadyWithdrawn(a)
	}
	return a, nil
}

func (s *state) amendAdvisory(id string, b wire.Amendment) (*event, wire.Response, *refusal) {
	a, no := s.revisable(id, b.Day)
	if no != nil {
		return nil, wire.Response{}, no
	}
	view := a.view()
	view.AmendedDay = &b.Day
	if b.Severity != nil {
		view.Severity = *b.Severity
	}
	change := &amendEvent{Advisory: id, Severity: b.Severity, Day: b.Day}
	if b.Ranges != nil {
		ranges, _ := wire.ParseRanges(a.pkg.ecosystem, b.Ranges) // admit has judged them
		change.Ranges, view.Ranges = storedRanges(ranges), wire.Ranges(ranges)
	}
	return &event{Amend: change}, wire.JSON(200, wire.AdvisoryBody{Advisory: view}), nil
}

func (s *state) withdrawAdvisory(id string, b wire.Withdrawal) (*event, wire.Response, *refusal) {
	a, no := s.revisable(id, b.Day)
	if no != nil {
		return nil, wire.Response{}, no
	}
	view := a.view()
	view.WithdrawnDay = &b.Day
	return &event{Withdraw: &withdrawEvent{Advisory: id, Day: b.Day}},
		wire.JSON(200, wire.AdvisoryBody{Advisory: view}), nil
}

func (s *state) flagExploited(id string, b wire.Exploited) (*event, wire.Response, *refusal) {
	a, no := s.revisable(id, b.Day)
	if no != nil {
		return nil, wire.Response{}, no
	}
	if a.exploited != nil {
		return nil, wire.Response{}, alreadyExploited(a)
	}
	since := b.Day
	if b.Since != nil {
		since = *b.Since
	}
	if since < a.published {
		return nil, wire.Response{}, beforePublication(a, since)
	}
	view := a.view()
	view.ExploitedDay = &since
	return &event{Exploited: &exploitedEvent{Advisory: id, Day: b.Day, Since: b.Since}},
		wire.JSON(200, wire.AdvisoryBody{Advisory: view}), nil
}

// acceptRisk judges the deployment after the day, because its id stands in the body and not in
// the path. An advisory that is not known is one the deployment has no exposure to.
func (s *state) acceptRisk(who caller, b wire.Acceptance) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	d := s.visibleDeployment(who, b.DeploymentID)
	if d == nil {
		return nil, wire.Response{}, unknownDeployment(b.DeploymentID)
	}
	if _, open := findExposure(d.exposures, b.AdvisoryID); !open {
		return nil, wire.Response{}, notExposed(d, b.AdvisoryID)
	}
	return &event{Accept: &acceptEvent{
			Deployment: b.DeploymentID, Advisory: b.AdvisoryID, Until: b.Until, Day: b.Day,
		}}, wire.JSON(201, wire.AcceptanceBody{Acceptance: wire.AcceptanceView{
			DeploymentID: b.DeploymentID, AdvisoryID: b.AdvisoryID, From: b.Day, Until: b.Until,
		}}), nil
}

// lateDays is how many days a scan may come after others (stage 4, "Late scans").
const lateDays = 14

func (s *state) recordScan(id string, b wire.Scan) (*event, wire.Response, *refusal) {
	if earliest := max(s.mark, s.day-lateDays); b.Day < earliest {
		return nil, wire.Response{}, tooLate(b.Day, earliest)
	}
	packages := slices.Clone(b.Packages)
	slices.SortFunc(packages, func(a, b wire.PackageVersion) int {
		return pkgName{a.Ecosystem, a.Package}.compare(pkgName{b.Ecosystem, b.Package})
	})
	scan := &scanEvent{Deployment: id, Day: b.Day, Releases: make(numbers, len(packages))}
	views := make([]wire.RunningView, len(packages))
	respelled, texts := false, make([]string, len(packages))
	for i, entry := range packages {
		name, written := pkgName{entry.Ecosystem, entry.Package}, entry.Version.String()
		r := s.release(name, entry.Version)
		if r == nil {
			return nil, wire.Response{}, unknownRelease(name, entry.Version)
		}
		scan.Releases[i] = r.number
		if written != r.version.String() {
			respelled, texts[i] = true, written
		}
		views[i] = wire.RunningView{
			Ecosystem: entry.Ecosystem, Package: entry.Package, Version: written,
		}
	}

	if respelled {
		scan.Written = strings.Join(texts, " ")
	}

	view := s.deployment(id).viewFor(s.now())
	if view.LastScanDay == nil || b.Day >= *view.LastScanDay { // else it runs what a later one said
		view.LastScanDay, view.Packages = &b.Day, views
	}
	return &event{Scan: scan}, wire.JSON(200, wire.DeploymentBody{Deployment: view}), nil
}

func (s *state) changeDeployment(id string, b wire.Change) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	change := &changeEvent{Deployment: id, Day: b.Day, Windows: b.Windows}
	view := s.deployment(id).viewFor(s.now())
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
	moves := make(numbers, 0, 2*len(upgrades))
	for _, u := range upgrades {
		moves = append(moves, u.Deployment, s.packages[u.Package].releases[u.Release].number)
	}
	return &event{Plan: &planEvent{
		Day: b.Day, Slots: b.Slots, Moves: moves, answer: s.planBody(b, upgrades),
	}}, wire.Response{Status: 201}, nil
}

func (s *state) yankRelease(b wire.Yank) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	name := pkgName{b.Ecosystem, b.Package}
	r := s.release(name, b.Version)
	if r == nil {
		return nil, wire.Response{}, unknownRelease(name, b.Version)
	}
	if r.yanked {
		return nil, wire.Response{}, alreadyYanked(r)
	}
	return &event{Yank: &yankEvent{Release: r.number, Day: b.Day}},
		wire.JSON(200, wire.YankBody{Yank: wire.YankView{
			Ecosystem: b.Ecosystem, Package: b.Package, Version: r.version.String(), Day: b.Day,
		}}), nil
}

// freezeDeployment judges the deployment after the day, because its id stands in the body and
// not in the path.
func (s *state) freezeDeployment(who caller, b wire.Freeze) (*event, wire.Response, *refusal) {
	if no := s.onTime(b.Day); no != nil {
		return nil, wire.Response{}, no
	}
	if s.visibleDeployment(who, b.DeploymentID) == nil {
		return nil, wire.Response{}, unknownDeployment(b.DeploymentID)
	}
	return &event{Freeze: &freezeEvent{
			Deployment: b.DeploymentID, From: b.From, Until: b.Until, Day: b.Day,
		}}, wire.JSON(201, wire.FreezeBody{Freeze: wire.FreezeView{
			DeploymentID: b.DeploymentID, From: b.From, Until: b.Until, Day: b.Day,
		}}), nil
}
