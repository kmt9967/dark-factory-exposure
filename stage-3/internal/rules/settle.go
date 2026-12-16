package rules

import (
	"fmt"
	"slices"
)

// Settle holds a proposed plan to rules 3 and 4. A lawful proposal comes back as it is.
// Otherwise it drops what rule 3 does not allow, as few upgrades as it takes where those of one
// deployment break a requirement together, and goes on as the starting policy does where rule 4
// does not let a slot stay free. It returns what it had to correct.
func Settle(in *Input, proposed []Upgrade) (plan []Upgrade, faults []string) {
	d := NewDraft(in)
	fault := func(u Upgrade, problem string) { faults = append(faults, fmt.Sprintf("%+v: %s", u, problem)) }

	// The upgrades that are fine by themselves, put on the plan's books to be judged together.
	n := len(in.Packages)
	kept := make([]Upgrade, 0, len(proposed))
	byDeployment := make([][]Upgrade, len(in.Deployments))
	var deployments []int // in the order of the proposal
	for _, u := range proposed {
		if problem := d.problem(u); problem != "" {
			fault(u, problem)
			continue
		}
		d.planned[u.Deployment*n+u.Package] = int32(u.Release + 1)
		kept = append(kept, u)
		if byDeployment[u.Deployment] == nil {
			deployments = append(deployments, u.Deployment)
		}
		byDeployment[u.Deployment] = append(byDeployment[u.Deployment], u)
	}
	dropped := false
	for _, deployment := range deployments {
		for _, u := range d.drop(deployment, byDeployment[deployment]) {
			fault(u, "breaks a requirement")
			dropped = true
		}
	}
	if dropped {
		kept = slices.DeleteFunc(kept, func(u Upgrade) bool {
			return d.planned[u.Deployment*n+u.Package] != int32(u.Release+1)
		})
	}

	for _, u := range kept {
		d.planned[u.Deployment*n+u.Package] = 0
	}
	if d.slotsFor(kept) <= in.Slots {
		for _, u := range kept {
			d.Add([]Upgrade{u}) // one by one: each deployment has been judged as a whole
		}
	} else {
		for _, set := range d.linked(deployments, kept) {
			if d.Cost(set) <= d.Free() {
				d.Add(set)
				continue
			}
			for _, u := range set {
				fault(u, "more than the plan's slots")
			}
		}
	}

	if d.Free() > 0 {
		lawful := len(d.upgrades)
		newWalk(d).run(true)
		for _, u := range d.upgrades[lawful:] {
			faults = append(faults, fmt.Sprintf("%+v would close an exposure in a free slot", u))
		}
	}
	return d.upgrades, faults
}

// slotsFor is how many slots the upgrades take as a plan by themselves.
func (d *Draft) slotsFor(upgrades []Upgrade) int {
	slots := 0
	seen := make([][]bool, len(d.m.in.Packages))
	for _, u := range upgrades {
		if p := &d.m.in.Packages[u.Package]; p.Shared {
			if seen[u.Package] == nil {
				seen[u.Package] = make([]bool, len(p.Releases))
			}
			if seen[u.Package][u.Release] {
				continue
			}
			seen[u.Package][u.Release] = true
		}
		slots++
	}
	return slots
}

// linked splits the plan into the parts that can be added one without the other: the upgrades
// of one deployment that requirements tie together.
func (d *Draft) linked(deployments []int, plan []Upgrade) (sets [][]Upgrade) {
	of := make([][]Upgrade, len(d.m.in.Deployments))
	for _, u := range plan {
		of[u.Deployment] = append(of[u.Deployment], u)
	}
	for _, deployment := range deployments {
		rest := of[deployment]
		for len(rest) > 0 {
			set := []Upgrade{rest[0]}
			rest = rest[1:]
			for i := 0; i < len(set); i++ {
				for j := 0; j < len(rest); j++ {
					if slices.Contains(d.m.links[set[i].Package], rest[j].Package) {
						set = append(set, rest[j])
						rest = slices.Delete(rest, j, j+1)
						j--
					}
				}
			}
			sets = append(sets, set)
		}
	}
	return sets
}

// broken finds a requirement that rule 3 judges and that does not hold, among the given
// upgrades of one deployment, which are on the plan's books. It returns the two packages: the
// one that has the requirement and the one it names.
func (d *Draft) broken(deployment int, upgrades []Upgrade) (holder, named int, found bool) {
	packages := d.m.in.Packages
	for _, u := range upgrades {
		release, upgraded, _ := d.version(deployment, u.Package)
		if !upgraded {
			continue // dropped
		}
		for _, q := range packages[u.Package].Releases[release].Requires {
			if !d.holds(deployment, q) {
				return u.Package, q.Package, true
			}
		}
		for _, h := range d.m.links[u.Package] {
			other, _, runs := d.version(deployment, h)
			if !runs {
				continue
			}
			if q, ok := requirementOn(&packages[h].Releases[other], u.Package); ok && !q.accepts(release) {
				return h, u.Package, true
			}
		}
	}
	return 0, 0, false
}

// drop takes off the deployment's upgrades until rule 3 holds for the rest, as few as it can,
// and returns them.
func (d *Draft) drop(deployment int, upgrades []Upgrade) (dropped []Upgrade) {
	if _, _, broken := d.broken(deployment, upgrades); !broken {
		return nil
	}
	n := len(d.m.in.Packages)
	// takeOff removes the upgrade of the package, if it has one, and returns how to undo that.
	takeOff := func(pkg int) (undo func(), ok bool) {
		if pkg < 0 {
			return nil, false
		}
		at := deployment*n + pkg
		was := d.planned[at]
		if was == 0 {
			return nil, false
		}
		d.planned[at] = 0
		return func() { d.planned[at] = was }, true
	}
	steps := searchSteps
	var mend func(left int) bool
	mend = func(left int) bool {
		holder, named, broken := d.broken(deployment, upgrades)
		if !broken {
			return true
		}
		if left == 0 || steps <= 0 {
			return false
		}
		steps--
		// One of the two has to go: with both kept the requirement stays broken.
		for _, pkg := range [2]int{holder, named} {
			if undo, ok := takeOff(pkg); ok {
				if mend(left - 1) {
					return true
				}
				undo()
			}
		}
		return false
	}
	mended := false
	for k := 1; k <= len(upgrades) && !mended && steps > 0; k++ {
		mended = mend(k)
	}
	for !mended { // the bound was reached: give up the holder, or what it names, one by one
		holder, named, broken := d.broken(deployment, upgrades)
		if !broken {
			break
		}
		if _, ok := takeOff(holder); !ok {
			takeOff(named)
		}
	}
	for _, u := range upgrades {
		if d.planned[deployment*n+u.Package] == 0 {
			dropped = append(dropped, u)
		}
	}
	return dropped
}
