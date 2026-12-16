package core

import (
	"exposure/internal/version"
	"exposure/internal/wire"
)

// How the state is shown in answers.

func (d *deployment) view() wire.DeploymentView {
	packages := make([]wire.RunningView, len(d.running))
	for i, r := range d.running {
		p := r.release.pkg
		packages[i] = wire.RunningView{
			Ecosystem: p.ecosystem, Package: p.name, Version: r.version,
		}
	}
	return wire.DeploymentView{
		ID: d.id, TeamID: d.team, Criticality: d.criticality, Windows: d.windows,
		Packages: packages, LastScanDay: d.lastScan,
	}
}

func (a *advisory) view() wire.AdvisoryView {
	return advisoryView(a.id, a.pkg.pkgName, a.ranges, a.severity, a.likelihood, a.published,
		a.exploitedDay)
}

func advisoryView(id string, pkg pkgName, ranges []version.Range, severity, likelihood int,
	published int64, exploited *int64) wire.AdvisoryView {
	return wire.AdvisoryView{
		ID: id, Ecosystem: pkg.ecosystem, Package: pkg.name, Ranges: wire.Ranges(ranges),
		Severity: severity, Likelihood: likelihood, PublishedDay: published, ExploitedDay: exploited,
	}
}

func (d *deployment) exposureView(e *exposure, day int64) wire.ExposureView {
	p := e.advisory.pkg
	return wire.ExposureView{
		DeploymentID: d.id, AdvisoryID: e.advisory.id, Ecosystem: p.ecosystem, Package: p.name,
		Version: d.running[e.slot].version, OpenedDay: e.opened, FixBy: e.fixBy,
		Exploited: e.advisory.exploitedDay != nil, Overdue: isOverdue(e.fixBy, day),
	}
}
