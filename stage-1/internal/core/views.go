package core

import (
	"exposure/internal/version"
	"exposure/internal/wire"
)

// How the state is shown in answers.

func (d *deployment) view() wire.DeploymentView {
	packages := make([]wire.RunningView, len(d.running))
	for i, r := range d.running {
		packages[i] = wire.RunningView{Package: r.pkg.name, Version: r.version.String()}
	}
	return wire.DeploymentView{
		ID: d.id, TeamID: d.team, Criticality: d.criticality, Windows: d.windows,
		Packages: packages, LastScanDay: d.lastScan,
	}
}

func (a *advisory) view() wire.AdvisoryView {
	return advisoryView(a.id, a.pkg.name, a.ranges, a.severity, a.likelihood, a.published,
		a.exploitedDay)
}

func advisoryView(id, pkg string, ranges []version.Range, severity, likelihood int,
	published int64, exploited *int64) wire.AdvisoryView {
	return wire.AdvisoryView{
		ID: id, Package: pkg, Ranges: wire.Ranges(ranges), Severity: severity,
		Likelihood: likelihood, PublishedDay: published, ExploitedDay: exploited,
	}
}

func (d *deployment) exposureView(e *exposure, day int64) wire.ExposureView {
	r := d.running[e.slot]
	return wire.ExposureView{
		DeploymentID: d.id, AdvisoryID: e.advisory.id, Package: r.pkg.name,
		Version: r.version.String(), OpenedDay: e.opened, FixBy: e.fixBy,
		Exploited: e.advisory.exploitedDay != nil, Overdue: isOverdue(e.fixBy, day),
	}
}
