package core

import (
	"slices"
	"strings"

	"exposure/internal/wire"
)

// The reads. Each makes its checks in the order of §4 and returns a view or a refusal.

// readingOf returns what a read asks for: the present, the end of an earlier day (stage 3,
// "Reading the past"), or that as it was known on some day since (stage 4, "Reading what was
// known"). problem is what is wrong with how that was written.
func (s *state) readingOf(at wire.Moment, problem string) (reading, *refusal) {
	r := s.now()
	if problem != "" {
		return r, refuse(422, wire.CodeValidationFailed, problem)
	}
	if at.AsOf != nil {
		r.day = *at.AsOf
		if r.day < s.floor || r.day > s.day {
			return r, outOfReach(s.floor, s.day)
		}
	}
	if at.Known != nil {
		r.known = *at.Known
		if first := max(r.day, s.mark); at.AsOf == nil || r.known < first || r.known > s.day {
			return r, unknowable(first, s.day)
		}
	}
	return r, nil
}

// showDeployment is GET /deployments/{id}.
func (s *state) showDeployment(token, id string, asOf *int64, problem string) (wire.DeploymentBody, *refusal) {
	who, no := s.reader(token)
	if no != nil {
		return wire.DeploymentBody{}, no
	}
	d := s.visibleDeployment(who, id)
	if d == nil {
		return wire.DeploymentBody{}, unknownDeployment(id)
	}
	r, no := s.readingOf(wire.Moment{AsOf: asOf}, problem)
	if no != nil {
		return wire.DeploymentBody{}, no
	}
	return wire.DeploymentBody{Deployment: d.viewFor(r)}, nil
}

// showAdvisory is GET /advisories/{id}.
func (s *state) showAdvisory(token, id string) (wire.AdvisoryBody, *refusal) {
	if no := s.opsOnly(token); no != nil {
		return wire.AdvisoryBody{}, no
	}
	a := s.advisory(id)
	if a == nil {
		return wire.AdvisoryBody{}, unknownAdvisory(id)
	}
	return wire.AdvisoryBody{Advisory: a.view()}, nil
}

// listExposures is GET /exposures: the exposures the caller may see that sort after the pair
// the query names. Deployment and advisory ids are compared one after the other, because the
// joined text sorts differently where an id contains a character below "/".
func (s *state) listExposures(token string, q wire.ExposureQuery) (wire.ExposuresBody, *refusal) {
	body := wire.ExposuresBody{}
	who, no := s.reader(token)
	if no != nil {
		return body, no
	}
	deployments := s.deployments
	if q.DeploymentID != "" {
		d := s.visibleDeployment(who, q.DeploymentID)
		if d == nil {
			return body, unknownDeployment(q.DeploymentID)
		}
		deployments = []*deployment{d}
	}
	r, no := s.readingOf(q.Moment, q.Problem)
	if no != nil {
		return body, no
	}

	first, _ := slices.BinarySearchFunc(deployments, q.AfterDeployment,
		func(d *deployment, id string) int { return strings.Compare(d.id, id) })
	for _, d := range deployments[first:] {
		if !who.maySee(d) {
			continue
		}
		scan, _ := d.scanFor(r)
		rows := s.exposuresFor(d, r, scan.running, q.Ecosystem)
		if d.id == q.AfterDeployment {
			at, found := findExposure(rows, q.AfterAdvisory)
			if found {
				at++
			}
			rows = rows[at:]
		}
		if room := q.Limit - len(body.Exposures); len(rows) > room {
			rows, body.HasMore = rows[:room], true
		}
		if len(rows) > 0 {
			via := topLevel(scan.running)
			for i := range rows {
				body.Exposures = append(body.Exposures, rows[i].viewFor(r, d, scan.running, via))
			}
		}
		if body.HasMore {
			break
		}
	}
	return body, nil
}

// summarize is GET /summary.
func (s *state) summarize(token string, at wire.Moment, problem string) (wire.SummaryView, *refusal) {
	if no := s.opsOnly(token); no != nil {
		return wire.SummaryView{}, no
	}
	r, no := s.readingOf(at, problem)
	if no != nil {
		return wire.SummaryView{}, no
	}
	sum := wire.SummaryView{Day: r.day}
	for _, d := range s.deployments {
		criticality := d.settingsOn(r.day).criticality
		s.eachOpen(d, r, func(a *advisory, opened int64) {
			severity, exploited := a.on(r.day).severity, a.exploitedFor(r)
			sum.OpenExposures++
			if exploited {
				sum.ExploitedOpen++
			}
			if d.acceptedOn(a, r.day) >= 0 {
				return // it is not overdue and weighs nothing
			}
			overdue := isOverdue(fixBy(opened, severity), r.day)
			if overdue {
				sum.Overdue++
			}
			sum.Risk += weight(criticality, severity, exploited, overdue)
		})
	}
	return sum, nil
}

// reader admits the callers that may read deployments and exposures: ops and teams.
func (s *state) reader(token string) (caller, *refusal) {
	who, known := s.callerOf(token)
	if !known {
		return "", unauthenticated()
	}
	if _, isTeam := who.team(); !isTeam && who != ops {
		return "", forbidden(who)
	}
	return who, nil
}

func (s *state) opsOnly(token string) *refusal {
	who, known := s.callerOf(token)
	if !known {
		return unauthenticated()
	}
	if who != ops {
		return forbidden(who)
	}
	return nil
}

// maySee tells whether a reader may see the deployment: ops all, a team its own.
func (c caller) maySee(d *deployment) bool { return c == ops || c == teamCaller(d.team) }

// visibleDeployment returns nil for a deployment that is unknown or hidden from the caller, so
// that a team cannot tell the two apart.
func (s *state) visibleDeployment(who caller, id string) *deployment {
	if d := s.deployment(id); d != nil && who.maySee(d) {
		return d
	}
	return nil
}
