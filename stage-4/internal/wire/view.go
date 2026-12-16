package wire

import (
	"bytes"
	"encoding/json"

	"exposure/internal/version"
)

// The views are the bodies of the answers. The core fills them and renders them with JSON;
// a refusal is rendered with Error.

// List renders as [] rather than null when it is empty. A []T assigns to it as it is.
type List[T any] []T

// MarshalJSON implements json.Marshaler.
func (l List[T]) MarshalJSON() ([]byte, error) {
	if len(l) == 0 {
		return []byte("[]"), nil
	}
	return marshal([]T(l))
}

// ReleaseView is one release: {"release": ...}.
type ReleaseView struct {
	Ecosystem version.Ecosystem     `json:"ecosystem"`
	Package   string                `json:"package"`
	Version   string                `json:"version"`
	Day       int64                 `json:"day"`
	Requires  List[RequirementView] `json:"requires"`
}

// ReleaseBody answers POST /releases.
type ReleaseBody struct {
	Release ReleaseView `json:"release"`
}

// RangeView is one range of an advisory; a nil bound renders as null.
type RangeView struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

// Ranges turns ranges into their answer form.
func Ranges(ranges []version.Range) List[RangeView] {
	out := make(List[RangeView], len(ranges))
	for i, r := range ranges {
		out[i] = RangeView{Introduced: bound(r.Introduced), Fixed: bound(r.Fixed)}
	}
	return out
}

func bound(v *version.V) *string {
	if v == nil {
		return nil
	}
	s := v.String()
	return &s
}

// RequirementView is one requirement of a release, its bounds written as they were.
type RequirementView struct {
	Package string    `json:"package"`
	Range   RangeView `json:"range"`
}

// Requirements turns requirements into their answer form.
func Requirements(requires []Requirement) List[RequirementView] {
	out := make(List[RequirementView], len(requires))
	for i, r := range requires {
		out[i] = RequirementView{r.Package, RangeView{bound(r.Range.Introduced), bound(r.Range.Fixed)}}
	}
	return out
}

// AdvisoryView is an advisory as shown to feed and ops.
type AdvisoryView struct {
	ID           string            `json:"advisory_id"`
	Ecosystem    version.Ecosystem `json:"ecosystem"`
	Package      string            `json:"package"`
	Ranges       List[RangeView]   `json:"ranges"`
	Severity     int               `json:"severity"`
	Likelihood   int               `json:"likelihood"`
	PublishedDay int64             `json:"published_day"`
	ExploitedDay *int64            `json:"exploited_day"`
	AmendedDay   *int64            `json:"amended_day"` // the day of the last amendment
	WithdrawnDay *int64            `json:"withdrawn_day"`
}

// AdvisoryBody answers the advisory endpoints.
type AdvisoryBody struct {
	Advisory AdvisoryView `json:"advisory"`
}

// RunningView is one package a deployment runs.
type RunningView struct {
	Ecosystem version.Ecosystem `json:"ecosystem"`
	Package   string            `json:"package"`
	Version   string            `json:"version"`
}

// DeploymentView is a deployment's record. Packages must be in package order.
type DeploymentView struct {
	ID          string            `json:"deployment_id"`
	TeamID      string            `json:"team_id"`
	Criticality int               `json:"criticality"`
	Windows     List[int]         `json:"windows"`
	Packages    List[RunningView] `json:"packages"`
	LastScanDay *int64            `json:"last_scan_day"`
}

// DeploymentBody answers the deployment endpoints.
type DeploymentBody struct {
	Deployment DeploymentView `json:"deployment"`
}

// TokenView says whose token changed, never the token. One of TeamID and Role is set.
type TokenView struct {
	TeamID string `json:"team_id,omitempty"`
	Role   string `json:"role,omitempty"`
	Day    int64  `json:"day"`
}

// TokenBody answers POST /tokens.
type TokenBody struct {
	Token TokenView `json:"token"`
}

// UpgradeView is one upgrade of a plan.
type UpgradeView struct {
	DeploymentID string            `json:"deployment_id"`
	Ecosystem    version.Ecosystem `json:"ecosystem"`
	Package      string            `json:"package"`
	Version      string            `json:"version"`
}

// PlanView is the plan of one day.
type PlanView struct {
	Day      int64             `json:"day"`
	Slots    int               `json:"slots"`
	Upgrades List[UpgradeView] `json:"upgrades"`
}

// PlanBody answers POST /plans.
type PlanBody struct {
	Plan PlanView `json:"plan"`
}

// ExposureView is one open exposure.
type ExposureView struct {
	DeploymentID string            `json:"deployment_id"`
	AdvisoryID   string            `json:"advisory_id"`
	Ecosystem    version.Ecosystem `json:"ecosystem"`
	Package      string            `json:"package"`
	Version      string            `json:"version"`
	Via          List[string]      `json:"via"` // the top-level packages that bring it in
	OpenedDay    int64             `json:"opened_day"`
	FixBy        int64             `json:"fix_by"`
	Exploited    bool              `json:"exploited"`
	Overdue      bool              `json:"overdue"`
	// AcceptedUntil is the last day of the acceptances covering the day read, nil when none does.
	AcceptedUntil *int64 `json:"accepted_until"`
}

// ExposuresBody answers GET /exposures.
type ExposuresBody struct {
	Exposures List[ExposureView] `json:"exposures"`
	HasMore   bool               `json:"has_more"`
}

// SummaryView answers GET /summary; it has no envelope.
type SummaryView struct {
	Day           int64 `json:"day"`
	OpenExposures int   `json:"open_exposures"`
	Overdue       int   `json:"overdue"`
	ExploitedOpen int   `json:"exploited_open"`
	Risk          int64 `json:"risk"`
}

// YankView is a yanked release, its version written as it was released.
type YankView struct {
	Ecosystem version.Ecosystem `json:"ecosystem"`
	Package   string            `json:"package"`
	Version   string            `json:"version"`
	Day       int64             `json:"day"`
}

// YankBody answers POST /yanks.
type YankBody struct {
	Yank YankView `json:"yank"`
}

// FreezeView is one freeze of a deployment.
type FreezeView struct {
	DeploymentID string `json:"deployment_id"`
	From         int64  `json:"from"`
	Until        int64  `json:"until"`
	Day          int64  `json:"day"`
}

// FreezeBody answers POST /freezes.
type FreezeBody struct {
	Freeze FreezeView `json:"freeze"`
}

// AcceptanceView is one acceptance of a deployment's exposure to an advisory.
type AcceptanceView struct {
	DeploymentID string `json:"deployment_id"`
	AdvisoryID   string `json:"advisory_id"`
	From         int64  `json:"from"`
	Until        int64  `json:"until"`
}

// AcceptanceBody answers POST /acceptances.
type AcceptanceBody struct {
	Acceptance AcceptanceView `json:"acceptance"`
}

// The error codes of the specification, plus the two the server needs of its own.
const (
	CodeValidationFailed = "validation_failed"
	CodeUnauthenticated  = "unauthenticated"
	CodeForbidden        = "forbidden"
	CodeNotFound         = "not_found"
	CodeInternal         = "internal_error"
	CodeUnavailable      = "unavailable"
)

type errorBody struct {
	Error errorView `json:"error"`
}

type errorView struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error renders a refusal in the one error shape.
func Error(status int, code, message string) Response {
	return JSON(status, errorBody{errorView{Code: code, Message: message}})
}

// JSON renders an answer.
func JSON(status int, v any) Response {
	body, err := marshal(v)
	if err != nil { // only a programming mistake can get here
		return Response{Status: 500,
			Body: []byte(`{"error":{"code":"internal_error","message":"the answer could not be rendered"}}`)}
	}
	return Response{Status: status, Body: body}
}

// marshal is json.Marshal without the HTML escaping, which only makes messages unreadable.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
