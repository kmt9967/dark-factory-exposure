package rules

import "slices"

// Draft is a plan in the making that always keeps rule 3, slots included.
type Draft struct {
	m        *model
	upgrades []Upgrade
	planned  []int32    // by deployment and package: the release it moves to plus one
	taken    [][]uint64 // by package, for shared ones: the releases with a slot
	used     int        // slots
	slots    int        // that the plan may take

	mem     *Memory  // what is kept between plans, or a memory for this draft alone
	scratch *Draft   // see clean
	key     []byte   // for looking things up
	closure *closure // see beyond

	spent   []int32              // by deployment: the steps its searches took, see deploymentSteps
	choices []*choices           // by deployment, built when a search first needs them
	alike   map[string][]uint64  // see choicesOf
	answers map[string][]Upgrade // see shared
	quick   map[string][]Upgrade // see some
}

// NewDraft starts an empty plan.
func NewDraft(in *Input) *Draft {
	return draftOn(index(in))
}

func draftOn(m *model) *Draft {
	in := m.in
	mem := in.Memory
	if mem == nil {
		mem = NewMemory()
	} else {
		mem.sync(in)
	}
	return &Draft{
		m: m, upgrades: []Upgrade{}, slots: in.Slots, mem: mem,
		planned: make([]int32, len(in.Deployments)*len(in.Packages)),
		taken:   make([][]uint64, len(in.Packages)),
		spent:   make([]int32, len(in.Deployments)),
		choices: make([]*choices, len(in.Deployments)),
	}
}

// Free is how many slots are left.
func (d *Draft) Free() int { return d.slots - d.used }

// Upgrades is the plan so far, in the order of the additions.
func (d *Draft) Upgrades() []Upgrade { return d.upgrades }

// price is the number of further slots that moving a deployment to the release takes: none
// when the release of a shared package is on the plan already.
func (d *Draft) price(pkg, release int) int {
	if t := d.taken[pkg]; t != nil && has(t, release) {
		return 0
	}
	return 1
}

// Cost is how many further slots the set, of one deployment, would take.
func (d *Draft) Cost(set []Upgrade) int {
	cost := 0
	for _, u := range set {
		cost += d.price(u.Package, u.Release)
	}
	return cost
}

// version is what the deployment runs of the package once the plan is carried out.
func (d *Draft) version(deployment, pkg int) (release int, upgraded, runs bool) {
	running := d.m.runs(deployment, pkg)
	if running == nil {
		return 0, false, false
	}
	if to := d.planned[deployment*len(d.m.in.Packages)+pkg]; to != 0 {
		return int(to - 1), true, true
	}
	return running.Release, false, true
}

// problem says what rule 3 has against the upgrade by itself, leaving requirements and slots
// aside, or "".
func (d *Draft) problem(u Upgrade) string {
	in := d.m.in
	if u.Deployment < 0 || u.Deployment >= len(in.Deployments) {
		return "no such deployment"
	}
	if !d.m.open[u.Deployment] {
		return "the deployment is frozen or the day is not in its windows"
	}
	if u.Package < 0 || u.Package >= len(in.Packages) {
		return "the deployment does not run the package"
	}
	running := d.m.runs(u.Deployment, u.Package)
	switch {
	case running == nil:
		return "the deployment does not run the package"
	case u.Release <= running.Release:
		return "not newer than what runs"
	case u.Release >= len(in.Packages[u.Package].Releases):
		return "not a released version"
	case in.Packages[u.Package].Releases[u.Release].Yanked:
		return "the release is yanked"
	case d.planned[u.Deployment*len(in.Packages)+u.Package] != 0:
		return "a second upgrade of the same package on the same deployment"
	}
	return ""
}

// at is the version of the package after the plan, or -1 when the deployment does not run it.
func (d *Draft) at(deployment, pkg int) int {
	if release, _, runs := d.version(deployment, pkg); runs {
		return release
	}
	return -1
}

// holds tells whether the deployment, after the plan, runs what the requirement asks for.
func (d *Draft) holds(deployment int, q Requirement) bool {
	release, _, runs := d.version(deployment, q.Package)
	return runs && q.accepts(release)
}

// keeps tells whether rule 3's third sentence holds for the given upgrades of one deployment,
// which are on the plan: every requirement of an upgraded package, and on one, holds.
func (d *Draft) keeps(deployment int, moved []Upgrade) bool {
	packages := d.m.in.Packages
	for _, u := range moved {
		for _, q := range packages[u.Package].Releases[u.Release].Requires {
			if !d.holds(deployment, q) {
				return false
			}
		}
		for _, h := range d.m.links[u.Package] {
			nd := d.m.requires(h, u.Package)
			if nd == nil {
				continue
			}
			if release := d.at(deployment, h); release >= 0 && !nd.accepts(release, u.Release) {
				return false
			}
		}
	}
	return true
}

// Allows tells whether rule 3, slots included, allows to add the upgrades of one deployment
// to the plan together.
func (d *Draft) Allows(set []Upgrade) bool {
	if len(set) == 0 {
		return false
	}
	deployment := set[0].Deployment
	for i, u := range set {
		if u.Deployment != deployment || d.problem(u) != "" ||
			slices.ContainsFunc(set[:i], func(v Upgrade) bool { return v.Package == u.Package }) {
			return false
		}
	}
	if d.Cost(set) > d.Free() {
		return false
	}
	n := len(d.m.in.Packages)
	for _, u := range set {
		d.planned[deployment*n+u.Package] = int32(u.Release + 1)
	}
	ok := d.keeps(deployment, set)
	for _, u := range set {
		d.planned[deployment*n+u.Package] = 0
	}
	return ok
}

// Add puts a set that Allows accepts on the plan.
func (d *Draft) Add(set []Upgrade) {
	wasFull := d.Free() <= 0
	for _, u := range set {
		d.used += d.price(u.Package, u.Release)
		d.planned[u.Deployment*len(d.m.in.Packages)+u.Package] = int32(u.Release + 1)
		if p := &d.m.in.Packages[u.Package]; p.Shared {
			if d.taken[u.Package] == nil {
				d.taken[u.Package] = make([]uint64, d.m.words(u.Package))
			}
			put(d.taken[u.Package], u.Release)
		}
		d.upgrades = append(d.upgrades, u)
	}
	if !wasFull && d.Free() <= 0 {
		// Only releases on the plan can still be moved to: every choice shrinks.
		clear(d.choices)
		d.alike = nil
		return
	}
	d.narrow(set)
}
