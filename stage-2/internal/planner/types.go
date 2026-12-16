// Package planner decides which upgrades go on a day's patch plan.
//
// It takes plain data and returns indexes into it, so it knows nothing of versions, requests or
// storage. Releases are given oldest first: a higher index is a newer version.
package planner

// Input is everything the service has been told that a plan may depend on.
type Input struct {
	Day   int64
	Slots int
	// What earlier plans had to share out, by day of the week (day mod 7): the sum of their
	// slots, and how many plans there were.
	PastSlots   [7]int64
	PastPlans   [7]int
	Quick       bool // other requests are waiting: use the cheap path
	Packages    []Package
	Deployments []Deployment // in deployment_id order
}

// Package is one package with its releases, oldest version first, and its advisories.
type Package struct {
	Name       string
	Shared     bool // all upgrades of it to one release take one slot together
	Releases   []Release
	Advisories []Advisory
}

// Release is one released version.
type Release struct {
	Day    int64 // the day it was released
	Yanked bool  // no plan may move to it
}

// Span is a range of days, both ends included.
type Span struct{ From, Until int64 }

// Advisory is one published advisory.
type Advisory struct {
	ID                   string
	Severity, Likelihood int
	Published, Exploited int64  // Exploited is -1 when not flagged
	Inside               []bool // Inside[i]: Releases[i] lies in one of its ranges
}

// Deployment is one deployment as its latest scan and changes left it.
type Deployment struct {
	ID          string
	Criticality int
	Windows     [7]bool
	Frozen      []Span // the freezes that are not over, also those still to begin
	LastScan    int64
	Running     []Running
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
}

// Upgrade is one entry of a plan: indexes into Deployments, Packages and the package's Releases.
type Upgrade struct{ Deployment, Package, Release int }
