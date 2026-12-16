package core

import (
	"slices"
	"strings"

	"exposure/internal/wire"
)

// The reads. Each makes its checks in the order of §4 and returns a view or a refusal.

// showDeployment is GET /deployments/{id}.
func (s *state) showDeployment(token, id string) (wire.DeploymentBody, *refusal) {
	who, no := s.reader(token)
	if no != nil {
		return wire.DeploymentBody{}, no
	}
	d := s.visibleDeployment(who, id)
	if d == nil {
		return wire.DeploymentBody{}, unknownDeployment(id)
	}
	return wire.DeploymentBody{Deployment: d.view()}, nil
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
	if q.Problem != "" {
		return body, refuse(422, wire.CodeValidationFailed, q.Problem)
	}

	first, _ := slices.BinarySearchFunc(deployments, q.AfterDeployment,
		func(d *deployment, id string) int { return strings.Compare(d.id, id) })
	for _, d := range deployments[first:] {
		if !who.maySee(d) {
			continue
		}
		rows := d.exposures
		if d.id == q.AfterDeployment {
			at, found := d.findExposure(q.AfterAdvisory)
			if found {
				at++
			}
			rows = rows[at:]
		}
		for i := range rows {
			if q.Ecosystem != "" && rows[i].advisory.pkg.ecosystem != q.Ecosystem {
				continue
			}
			if len(body.Exposures) == q.Limit {
				body.HasMore = true
				return body, nil
			}
			body.Exposures = append(body.Exposures, d.exposureView(&rows[i], s.day))
		}
	}
	return body, nil
}

// summarize is GET /summary.
func (s *state) summarize(token string) (wire.SummaryView, *refusal) {
	sum := wire.SummaryView{Day: s.day}
	if no := s.opsOnly(token); no != nil {
		return sum, no
	}
	for _, d := range s.deployments {
		sum.OpenExposures += len(d.exposures)
		for i := range d.exposures {
			e := &d.exposures[i]
			if isOverdue(e.fixBy, s.day) {
				sum.Overdue++
			}
			if e.advisory.exploitedDay != nil {
				sum.ExploitedOpen++
			}
			sum.Risk += d.weight(e, s.day)
		}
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
