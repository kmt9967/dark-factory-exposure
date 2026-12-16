// Package wire is the form of everything that crosses the HTTP boundary: the requests,
// decoded strictly, and the answers. It holds no state and decides no domain rule.
package wire

import "exposure/internal/version"

// Op names one of the POSTs that change state.
type Op int

const (
	OpRelease Op = iota + 1
	OpAdvisory
	OpExploited
	OpScan
	OpChange
	OpToken
	OpPlan
	OpYank
	OpFreeze
	OpAmend
	OpWithdraw
	OpAccept
)

// Request is one of those POSTs as the surface received it. Token, caller, path id and
// repeated key are judged by the core, in the order the specification gives, so a request
// with a bad body or key still reaches it and only carries the reason in Problem.
type Request struct {
	Token       string   // "" when missing or not a Bearer token
	Op          Op       //
	PathID      string   // deployment or advisory id in the path, "" when none
	Key         string   // "" when missing or invalid; then Problem is set
	Fingerprint [32]byte // SHA-256 of path + canonical JSON body (raw bytes if not JSON)
	Body        any      // the value type below that fits Op; nil when Problem is set
	Problem     string   // why body or key fails validation; "" when they are valid
}

// Response is a finished answer. Body is nil for a 204.
type Response struct {
	Status int
	Body   []byte
}

// Release is the body of POST /releases.
type Release struct {
	Ecosystem version.Ecosystem `json:"ecosystem"` // Plain when the body names none
	Package   string            `json:"package"`
	Version   version.V         `json:"version"`
	Day       int64             `json:"day"`
	Requires  []Requirement     `json:"requires"` // as written; empty when the body has none
}

// Requirement is one package of the release's ecosystem that it works only with in a range.
// No release names its own package, or one twice.
type Requirement struct {
	Package string        `json:"package"`
	Range   version.Range `json:"range"` // bounds in the release's ecosystem
}

// Advisory is the body of POST /advisories.
type Advisory struct {
	ID         string            `json:"advisory_id"`
	Ecosystem  version.Ecosystem `json:"ecosystem"`
	Package    string            `json:"package"`
	Ranges     []version.Range   `json:"ranges"` // bounds in Ecosystem's versions
	Severity   int               `json:"severity"`
	Likelihood int               `json:"likelihood"`
	Day        int64             `json:"day"`
}

// Exploited is the body of POST /advisories/{id}/exploited. Since is the day from which the
// advisory is exploited when that is not Day: 0 <= Since <= Day, nil when the body has none.
type Exploited struct {
	Day   int64  `json:"day"`
	Since *int64 `json:"since,omitempty"`
}

// Amendment is the body of POST /advisories/{id}/amendments. At least one of Ranges and
// Severity is present; a nil one is absent.
type Amendment struct {
	Day      int64       `json:"day"`
	Ranges   []RangeText `json:"ranges,omitempty"`
	Severity *int        `json:"severity,omitempty"`
}

// RangeText is a range as written, a nil bound for null. How a version is written depends on
// the advisory's ecosystem, which the body does not say; ParseRanges judges it.
type RangeText struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

// Withdrawal is the body of POST /advisories/{id}/withdrawal.
type Withdrawal struct {
	Day int64 `json:"day"`
}

// Acceptance is the body of POST /acceptances: Day <= Until.
type Acceptance struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	Until        int64  `json:"until"`
	Day          int64  `json:"day"`
}

// PackageVersion is one entry of a scan.
type PackageVersion struct {
	Ecosystem version.Ecosystem `json:"ecosystem"`
	Package   string            `json:"package"`
	Version   version.V         `json:"version"`
}

// Scan is the body of POST /deployments/{id}/scans. No package of one ecosystem is listed twice.
type Scan struct {
	Day      int64            `json:"day"`
	Packages []PackageVersion `json:"packages"`
}

// Change is the body of POST /deployments/{id}/changes. A nil field is absent; at least one
// of the two is present.
type Change struct {
	Day         int64 `json:"day"`
	Criticality *int  `json:"criticality,omitempty"`
	Windows     []int `json:"windows,omitempty"`
}

// Token is the body of POST /tokens. Exactly one of Role ("feed" or "scanner") and TeamID
// is set.
type Token struct {
	Day    int64  `json:"day"`
	Role   string `json:"role,omitempty"`
	TeamID string `json:"team_id,omitempty"`
	Token  string `json:"token"`
}

// Plan is the body of POST /plans.
type Plan struct {
	Day   int64 `json:"day"`
	Slots int   `json:"slots"`
}

// Yank is the body of POST /yanks. Version may be written another way than it was released.
type Yank struct {
	Ecosystem version.Ecosystem `json:"ecosystem"`
	Package   string            `json:"package"`
	Version   version.V         `json:"version"`
	Day       int64             `json:"day"`
}

// Freeze is the body of POST /freezes: Day <= From <= Until.
type Freeze struct {
	DeploymentID string `json:"deployment_id"`
	From         int64  `json:"from"`
	Until        int64  `json:"until"`
	Day          int64  `json:"day"`
}

// Team is a team of the reset body.
type Team struct {
	ID    string `json:"team_id"`
	Token string `json:"token"`
}

// Deployment is a deployment of the reset body.
type Deployment struct {
	ID          string `json:"deployment_id"`
	TeamID      string `json:"team_id"`
	Criticality int    `json:"criticality"`
	Windows     []int  `json:"windows"`
}

// Fleet is the body of POST /_test/reset.
type Fleet struct {
	Teams        []Team       `json:"teams"`
	Deployments  []Deployment `json:"deployments"`
	FeedToken    string       `json:"feed_token"`
	ScannerToken string       `json:"scanner_token"`
	OpsToken     string       `json:"ops_token"`
}

// Moment is the past a read asks about. AsOf is the day, nil for the present. Known, when
// given, is the day whose knowledge of AsOf is wanted; it never comes without AsOf and is not
// below it.
type Moment struct{ AsOf, Known *int64 }

// ExposureQuery is the query of GET /exposures. Problem says why limit, after, ecosystem,
// as_of or known is badly written; it is reported only once the deployment id has been judged.
// Whether the days are in reach is for the core to judge.
type ExposureQuery struct {
	DeploymentID    string            // "" for every deployment the caller may see
	Ecosystem       version.Ecosystem // "" for every ecosystem
	Limit           int               // 1 to 500
	AfterDeployment string            // "" when there is no after
	AfterAdvisory   string
	Moment
	Problem string
}
