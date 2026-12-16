package core

import (
	"slices"
	"strings"

	"exposure/internal/wire"
)

// The reads. Each makes its checks in the order of §4 and returns a view or a refusal.

// dayRead returns the day a read is about: the highest accepted one, or the earlier one it asks
// for (stage 3, "Reading the past"). problem is what is wrong with how that was written.
func (s *state) dayRead(asOf *int64, problem string) (int64, *refusal) {
	switch {
	case problem != "":
		return 0, refuse(422, wire.CodeValidationFailed, problem)
	case asOf == nil:
		return s.day, nil
	case *asOf < s.floor || *asOf > s.day:
		return 0, outOfReach(s.floor, s.day)
	default:
		return *asOf, nil
	}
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
	day, no := s.dayRead(asOf, problem)
	if no != nil {
		return wire.DeploymentBody{}, no
	}
	return wire.DeploymentBody{Deployment: d.viewOn(day)}, nil
}

// showAdvisory is GET /advisories/{id}.
func (s *state) showAdvisory(token, id string) (wire.AdvisoryBody, *refusal) {
	if no := s.opsOnly(token); no != nil {
		return wire.AdvisoryBody{}, no
	}
	a := s.advisories[id]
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
	day, no := s.dayRead(q.AsOf, q.Problem)
	if no != nil {
		return body, no
	}

	first, _ := slices.BinarySearchFunc(deployments, q.AfterDeployment,
		func(d *deployment, id string) int { return strings.Compare(d.id, id) })
	for _, d := range deployments[first:] {
		if !who.maySee(d) {
			continue
		}
		scan, _ := d.scanOn(day)
		rows := s.exposuresOn(d, day, scan.running, q.Ecosystem)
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
				body.Exposures = append(body.Exposures, rows[i].viewOn(day, d.id, scan.running, via))
			}
		}
		if body.HasMore {
			break
		}
	}
	return body, nil
}

// summarize is GET /summary.
func (s *state) summarize(token string, asOf *int64, problem string) (wire.SummaryView, *refusal) {
	if no := s.opsOnly(token); no != nil {
		return wire.SummaryView{}, no
	}
	day, no := s.dayRead(asOf, problem)
	if no != nil {
		return wire.SummaryView{}, no
	}
	sum := wire.SummaryView{Day: day}
	for _, d := range s.deployments {
		criticality := d.settingsOn(day).criticality
		s.eachOpen(d, day, func(a *advisory, opened int64) {
			exploited, overdue := a.exploitedBy(day), isOverdue(fixBy(opened, a.severity), day)
			sum.OpenExposures++
			if overdue {
				sum.Overdue++
			}
			if exploited {
				sum.ExploitedOpen++
			}
			sum.Risk += weight(criticality, a.severity, exploited, overdue)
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
