package core

import "exposure/internal/wire"

// How the state is shown in answers.

// viewFor shows the deployment as a reading has it.
func (d *deployment) viewFor(r reading) wire.DeploymentView {
	set := d.settingsOn(r.day)
	view := wire.DeploymentView{
		ID: d.id, TeamID: d.team, Criticality: set.criticality, Windows: set.windows,
	}
	if scan, scanned := d.scanFor(r); scanned {
		view.LastScanDay = &scan.from.day
		for _, r := range scan.running {
			view.Packages = append(view.Packages, wire.RunningView{
				Ecosystem: r.release.pkg.ecosystem, Package: r.release.pkg.name, Version: r.version,
			})
		}
	}
	return view
}

func (a *advisory) view() wire.AdvisoryView {
	now := a.current()
	view := wire.AdvisoryView{
		ID: a.id, Ecosystem: a.pkg.ecosystem, Package: a.pkg.name, Ranges: wire.Ranges(now.ranges),
		Severity: now.severity, Likelihood: a.likelihood, PublishedDay: a.published,
		AmendedDay: a.amended,
	}
	if a.exploited != nil {
		view.ExploitedDay = &a.exploited.since
	}
	if now.withdrawn {
		view.WithdrawnDay = &now.from.day
	}
	return view
}

// viewFor shows an exposure of a deployment as a reading has it, when the deployment ran the
// given packages and via were the top-level ones that each of them comes from.
func (e *exposure) viewFor(r reading, d *deployment, runs []running, via [][]string) wire.ExposureView {
	a, opened := e.advisory, e.opened.day
	view := wire.ExposureView{
		DeploymentID: d.id, AdvisoryID: a.id, Ecosystem: a.pkg.ecosystem, Package: a.pkg.name,
		Version: runs[e.slot].version, Via: via[e.slot], OpenedDay: opened,
		FixBy: fixBy(opened, a.on(r.day).severity), Exploited: a.exploitedFor(r),
	}
	if until := d.acceptedOn(a, r.day); until >= 0 {
		view.AcceptedUntil = &until
	} else {
		view.Overdue = isOverdue(view.FixBy, r.day)
	}
	return view
}
