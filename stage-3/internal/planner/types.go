// Package planner decides which upgrades go on a day's patch plan.
//
// It takes the plain data of package rules and returns indexes into it, so it knows nothing of
// versions, requests or storage.
package planner

import "exposure/internal/rules"

// The planner's data is that of the rules, so that one input serves both.
type (
	Input       = rules.Input
	Package     = rules.Package
	Release     = rules.Release
	Advisory    = rules.Advisory
	Deployment  = rules.Deployment
	Running     = rules.Running
	Open        = rules.Open
	Span        = rules.Span
	Upgrade     = rules.Upgrade
	Requirement = rules.Requirement
)
