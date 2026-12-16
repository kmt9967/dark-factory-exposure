package wire

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"exposure/internal/version"
)

// Each Decode function returns the body as its type, or the first reason it is not one.

// Decode reads the body of one of the POSTs into the value type that fits op.
func Decode(op Op, body []byte) (any, error) {
	v, err := parse(body)
	if err != nil {
		return nil, err
	}
	return decodeValue(op, v)
}

func decodeValue(op Op, v any) (any, error) {
	r := &reader{}
	var out any
	switch op {
	case OpRelease:
		out = decodeRelease(r, v)
	case OpAdvisory:
		out = decodeAdvisory(r, v)
	case OpExploited:
		o := r.object(v, "the body", "day")
		out = Exploited{Day: r.day(o)}
	case OpScan:
		out = decodeScan(r, v)
	case OpChange:
		out = decodeChange(r, v)
	case OpToken:
		out = decodeToken(r, v)
	case OpYank:
		out = decodeYank(r, v)
	case OpFreeze:
		out = decodeFreeze(r, v)
	case OpPlan:
		o := r.object(v, "the body", "day", "slots")
		out = Plan{Day: r.day(o), Slots: int(r.integer(o, "slots", 0, 1000))}
	default:
		r.fail("unknown operation %d", op)
	}
	if r.err != nil {
		return nil, r.err
	}
	return out, nil
}

func decodeRelease(r *reader, v any) Release {
	o := r.object(v, "the body", "ecosystem", "package", "version", "day", "requires")
	e := r.ecosystem(o)
	release := Release{Ecosystem: e, Package: r.packageName(o), Version: r.version(o, "version", e), Day: r.day(o)}
	if _, given := o["requires"]; given {
		release.Requires = r.requirements(o, release.Package, e)
	}
	return release
}

// requirements is the field "requires" of a release of the package own.
func (r *reader) requirements(o map[string]any, own string, e version.Ecosystem) []Requirement {
	entries := r.list(o, "requires", 0, maxRequires)
	out := make([]Requirement, 0, len(entries))
	for _, entry := range entries {
		o := r.object(entry, "a requirement", "package", "range")
		name := r.packageName(o)
		switch {
		case name == own:
			r.fail("a release cannot require its own package")
		case slices.ContainsFunc(out, func(q Requirement) bool { return q.Package == name }):
			r.fail("the package %q is required twice", name)
		}
		bounds := r.object(r.field(o, "range"), "a range", "introduced", "fixed")
		out = append(out, Requirement{name, r.versionRange(bounds, e)})
	}
	return out
}

// versionRange reads the two bounds of a range object.
func (r *reader) versionRange(o map[string]any, e version.Ecosystem) version.Range {
	from, to := r.bound(o, "introduced", e), r.bound(o, "fixed", e)
	if from != nil && to != nil && from.Compare(*to) >= 0 {
		r.fail("introduced must be older than fixed")
	}
	return version.Range{Introduced: from, Fixed: to}
}

func decodeYank(r *reader, v any) Yank {
	o := r.object(v, "the body", "ecosystem", "package", "version", "day")
	e := r.ecosystem(o)
	return Yank{Ecosystem: e, Package: r.packageName(o), Version: r.version(o, "version", e), Day: r.day(o)}
}

func decodeFreeze(r *reader, v any) Freeze {
	o := r.object(v, "the body", "deployment_id", "from", "until", "day")
	f := Freeze{DeploymentID: r.id(o, "deployment_id"), Day: r.day(o)}
	f.From = r.integer(o, "from", 0, MaxDay)
	f.Until = r.integer(o, "until", 0, MaxDay)
	switch {
	case f.From < f.Day:
		r.fail("from must not be before day")
	case f.Until < f.From:
		r.fail("until must not be before from")
	}
	return f
}

func decodeAdvisory(r *reader, v any) Advisory {
	o := r.object(v, "the body", "advisory_id", "ecosystem", "package", "ranges", "severity", "likelihood", "day")
	a := Advisory{
		ID:         r.id(o, "advisory_id"),
		Ecosystem:  r.ecosystem(o),
		Package:    r.packageName(o),
		Severity:   int(r.integer(o, "severity", 0, 100)),
		Likelihood: int(r.integer(o, "likelihood", 0, 1000)),
		Day:        r.day(o),
	}
	for _, entry := range r.list(o, "ranges", 1, 10) {
		a.Ranges = append(a.Ranges, r.versionRange(r.object(entry, "a range", "introduced", "fixed"), a.Ecosystem))
	}
	return a
}

func decodeScan(r *reader, v any) Scan {
	o := r.object(v, "the body", "day", "packages")
	entries := r.list(o, "packages", 0, -1)
	s := Scan{Day: r.day(o), Packages: make([]PackageVersion, 0, len(entries))}
	type name struct {
		ecosystem version.Ecosystem
		pkg       string
	}
	seen := make(map[name]bool, len(entries))
	for _, entry := range entries {
		o := r.object(entry, "a package", "ecosystem", "package", "version")
		e := r.ecosystem(o)
		p := PackageVersion{Ecosystem: e, Package: r.packageName(o), Version: r.version(o, "version", e)}
		if seen[name{e, p.Package}] {
			r.fail("the package %q of %s is listed twice", p.Package, e)
		}
		seen[name{e, p.Package}] = true
		s.Packages = append(s.Packages, p)
		if r.err != nil {
			break
		}
	}
	return s
}

func decodeChange(r *reader, v any) Change {
	o := r.object(v, "the body", "day", "criticality", "windows")
	c := Change{Day: r.day(o)}
	_, hasCriticality := o["criticality"]
	_, hasWindows := o["windows"]
	if hasCriticality {
		n := r.criticality(o)
		c.Criticality = &n
	}
	if hasWindows {
		c.Windows = r.windows(o)
	}
	if !hasCriticality && !hasWindows {
		r.fail("a change needs criticality, windows or both")
	}
	return c
}

func decodeToken(r *reader, v any) Token {
	o := r.object(v, "the body", "role", "team_id", "token", "day")
	t := Token{Day: r.day(o), Token: r.secret(o, "token")}
	_, hasRole := o["role"]
	_, hasTeam := o["team_id"]
	switch {
	case hasRole == hasTeam:
		r.fail("the body must name exactly one of role and team_id")
	case hasRole:
		t.Role = r.text(o, "role")
		if t.Role != "feed" && t.Role != "scanner" {
			r.fail(`role must be "feed" or "scanner"`)
		}
	default:
		t.TeamID = r.id(o, "team_id")
	}
	return t
}

// DecodeFleet reads the body of POST /_test/reset. Team ids and deployment ids are each
// unique, and no two callers share a token.
func DecodeFleet(body []byte) (Fleet, error) {
	v, err := parse(body)
	if err != nil {
		return Fleet{}, err
	}
	r := &reader{}
	o := r.object(v, "the body", "teams", "deployments", "feed_token", "scanner_token", "ops_token")
	tokens := map[string]bool{}
	unique := func(token string) {
		if tokens[token] {
			r.fail("two callers have the same token")
		}
		tokens[token] = true
	}

	f := Fleet{
		FeedToken:    r.secret(o, "feed_token"),
		ScannerToken: r.secret(o, "scanner_token"),
		OpsToken:     r.secret(o, "ops_token"),
	}
	unique(f.FeedToken)
	unique(f.ScannerToken)
	unique(f.OpsToken)

	teams := map[string]bool{}
	for _, entry := range r.list(o, "teams", 0, -1) {
		o := r.object(entry, "a team", "team_id", "token")
		t := Team{ID: r.id(o, "team_id"), Token: r.secret(o, "token")}
		if teams[t.ID] {
			r.fail("the team %q is listed twice", t.ID)
		}
		teams[t.ID] = true
		unique(t.Token)
		f.Teams = append(f.Teams, t)
		if r.err != nil {
			break
		}
	}

	deployments := map[string]bool{}
	for _, entry := range r.list(o, "deployments", 0, -1) {
		o := r.object(entry, "a deployment", "deployment_id", "team_id", "criticality", "windows")
		d := Deployment{
			ID:          r.id(o, "deployment_id"),
			TeamID:      r.id(o, "team_id"),
			Criticality: r.criticality(o),
			Windows:     r.windows(o),
		}
		if deployments[d.ID] {
			r.fail("the deployment %q is listed twice", d.ID)
		}
		deployments[d.ID] = true
		if !teams[d.TeamID] {
			r.fail("the deployment %q names a team that is not listed", d.ID)
		}
		f.Deployments = append(f.Deployments, d)
		if r.err != nil {
			break
		}
	}
	if r.err != nil {
		return Fleet{}, r.err
	}
	return f, nil
}

// The bounds of limit in GET /exposures.
const (
	defaultLimit = 100
	maxLimit     = 500
	maxRequires  = 10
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
	if _, ok := values["as_of"]; ok {
		if day, problem := parseAsOf(values["as_of"]); problem != "" {
			q.Problem = problem
		} else {
			q.AsOf = &day
		}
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

// ParseAsOf reads the query of GET /summary and GET /deployments/{id}: the day asked for, nil
// for the present, or why the query is badly written.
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
