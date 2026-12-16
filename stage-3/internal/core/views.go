package core

import (
	"exposure/internal/version"
	"exposure/internal/wire"
)

// How the state is shown in answers.

// viewOn shows the deployment as it stood at the end of a day.
func (d *deployment) viewOn(day int64) wire.DeploymentView {
	set := d.settingsOn(day)
	view := wire.DeploymentView{
		ID: d.id, TeamID: d.team, Criticality: set.criticality, Windows: set.windows,
	}
	if scan, scanned := d.scanOn(day); scanned {
		view.LastScanDay = &scan.day
		for _, r := range scan.running {
			view.Packages = append(view.Packages, wire.RunningView{
				Ecosystem: r.release.pkg.ecosystem, Package: r.release.pkg.name, Version: r.version,
			})
		}
	}
	return view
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

// viewOn shows the exposure as it stood at the end of a day, when the deployment ran the given
// packages and via were the top-level ones that each of them comes from.
func (e *exposure) viewOn(day int64, deployment string, runs []running, via [][]string) wire.ExposureView {
	p := e.advisory.pkg
	return wire.ExposureView{
		DeploymentID: deployment, AdvisoryID: e.advisory.id, Ecosystem: p.ecosystem, Package: p.name,
		Version: runs[e.slot].version, Via: via[e.slot], OpenedDay: e.opened, FixBy: e.fixBy,
		Exploited: e.advisory.exploitedBy(day), Overdue: isOverdue(e.fixBy, day),
	}
}
