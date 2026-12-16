// Package rules knows which plans the specification allows (rules 3 and 4 of §1, as stages 2
// and 3 widen them) and holds the starting policy.
//
// It takes plain data and returns indexes into it, so it knows nothing of versions, requests or
// storage. Releases are given oldest first: a higher index is a newer version, and a range of
// versions is a range of indexes.
package rules

// Input is everything the service has been told that a plan may depend on.
type Input struct {
	Day   int64
	Slots int
	// What earlier plans had to share out, by day of the week (day mod 7): the sum of their
	// slots, and how many plans there were.
	PastSlots   [7]int64
	PastPlans   [7]int
	Recent      []DayPlan // the plans of the last 14 days, oldest first, with this Input's indexes
	ScanLags    [15]int   // accepted scans by how many days they came after the day they are of
	Quick       bool      // other requests are waiting: use the cheap path
	Packages    []Package
	Deployments []Deployment // in deployment_id order

	Memory *Memory // what earlier plans found out, or nil; only one plan at a time touches it

	proven *proof // the plan Quick made of this Input, until Settle has seen it
}

// DayPlan is the upgrades the plan of one day asked for.
type DayPlan struct {
	Day      int64
	Upgrades []Upgrade
}

// Package is one package with its releases, oldest version first, and its advisories.
type Package struct {
	Name       string
	Shared     bool // all upgrades of it to one release take one slot together
	Releases   []Release
	Advisories []Advisory

	Revision uint64 // another number whenever anything in this Package changed, its indexes included
}

// Release is one released version.
type Release struct {
	Day      int64 // the day it was released
	Yanked   bool  // no plan may move to it
	Requires []Requirement
}

// Requirement is one package that a release works only with in some versions. It holds on a
// deployment that runs Packages[Package] at a release index in [From, To). Package is -1 when
// no such package is known; the requirement then never holds.
type Requirement struct {
	Package, From, To int
	Capped            bool // the range has an upper end, so releases still to come may fall outside it
}

// Span is a range of days, both ends included.
type Span struct{ From, Until int64 }

// Advisory is one published advisory.
type Advisory struct {
	ID                   string
	Severity, Likelihood int
	Published, Exploited int64  // Exploited is -1 when not flagged
	Inside               []bool // Inside[i]: Releases[i] lies in one of its ranges
	Withdrawn            bool   // taken back: it exposes nothing
}

// Deployment is one deployment as its latest scan and changes left it.
type Deployment struct {
	ID          string
	Team        int // equal numbers are one team
	Criticality int
	Windows     [7]bool
	Frozen      []Span // the freezes that are not over, also those still to begin
	LastScan    int64
	Running     []Running // each package at most once
}

// Running is one package a deployment runs: indexes into Packages and its Releases.
type Running struct {
	Package, Release int
	Open             []Open
}

// Open is one open exposure; Advisory is an index into the package's Advisories.
type Open struct {
	Advisory      int
	Opened, FixBy int64
	// AcceptedUntil is the last day of its acceptances, -1 when it has none. The exposure is
	// accepted on a day d when d <= AcceptedUntil.
	AcceptedUntil int64
}

// Upgrade is one entry of a plan: indexes into Deployments, Packages and the package's Releases.
type Upgrade struct{ Deployment, Package, Release int }
