package wire

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"exposure/internal/version"
)

// The bounds of limit in GET /exposures.
const (
	defaultLimit = 100
	maxLimit     = 500
)

// noDeployment stands for a deployment_id that was given but is empty. No id contains a
// slash, so the core answers it like any other unknown id.
const noDeployment = "/"

// ParseExposureQuery reads the query string of GET /exposures. Other parameters are ignored.
func ParseExposureQuery(raw string) ExposureQuery {
	q := ExposureQuery{Limit: defaultLimit}
	values, err := url.ParseQuery(raw)
	if err != nil {
		q.Problem = "the query string is malformed"
	}
	if ids, ok := values["deployment_id"]; ok {
		if q.DeploymentID = ids[0]; q.DeploymentID == "" {
			q.DeploymentID = noDeployment
		}
	}
	if given, ok := values["limit"]; ok {
		n, err := parseLimit(given)
		if err != nil {
			q.Problem = err.Error()
		} else {
			q.Limit = n
		}
	}
	if given, ok := values["ecosystem"]; ok {
		e, known := version.ParseEcosystem(given[0])
		if len(given) != 1 || !known {
			q.Problem = `ecosystem must be "plain", "wren", "heron" or "crane"`
		} else {
			q.Ecosystem = e
		}
	}
	if moment, problem := parseMoment(values); problem != "" {
		q.Problem = problem
	} else {
		q.Moment = moment
	}
	if given, ok := values["after"]; ok {
		deployment, advisory, ok := strings.Cut(given[0], "/")
		if len(given) != 1 || !ok || !ValidID(deployment) || !ValidID(advisory) {
			q.Problem = "after must be <deployment_id>/<advisory_id>"
		} else {
			q.AfterDeployment, q.AfterAdvisory = deployment, advisory
		}
	}
	return q
}

// ParseAsOf reads the query of GET /deployments/{id}: the day asked for, nil for the present,
// or why the query is badly written. Other parameters, known among them, are ignored.
func ParseAsOf(raw string) (asOf *int64, problem string) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, "the query string is malformed"
	}
	given, ok := values["as_of"]
	if !ok {
		return nil, ""
	}
	day, problem := parseAsOf(given)
	if problem != "" {
		return nil, problem
	}
	return &day, ""
}

// ParseMoment reads the query of GET /summary: the past asked for, or why the query is badly
// written.
func ParseMoment(raw string) (m Moment, problem string) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return Moment{}, "the query string is malformed"
	}
	return parseMoment(values)
}

// parseMoment reads as_of and then known, so that a bad as_of is the one named.
func parseMoment(values url.Values) (Moment, string) {
	var m Moment
	if given, ok := values["as_of"]; ok {
		day, problem := parseAsOf(given)
		if problem != "" {
			return Moment{}, problem
		}
		m.AsOf = &day
	}
	if given, ok := values["known"]; ok {
		day, problem := parseAsOf(given)
		if problem != "" || m.AsOf == nil || day < *m.AsOf {
			return Moment{}, "known needs as_of and must be a day from it to the newest one the service has reached"
		}
		m.Known = &day
	}
	return m, ""
}

// parseAsOf reads a day written as limit is: one value, digits only.
func parseAsOf(given []string) (day int64, problem string) {
	if len(given) == 1 && given[0] != "" && strings.TrimLeft(given[0], "0123456789") == "" {
		if n, err := strconv.ParseInt(given[0], 10, 64); err == nil && n <= MaxDay {
			return n, ""
		}
	}
	return 0, "as_of must be a day that the service has reached"
}

func parseLimit(given []string) (int, error) {
	bad := fmt.Errorf("limit must be an integer from 1 to %d", maxLimit)
	if len(given) != 1 || given[0] == "" || strings.TrimLeft(given[0], "0123456789") != "" {
		return 0, bad
	}
	n, err := strconv.Atoi(given[0])
	if err != nil || n < 1 || n > maxLimit {
		return 0, bad
	}
	return n, nil
}
