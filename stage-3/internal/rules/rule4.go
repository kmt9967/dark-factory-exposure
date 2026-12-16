package rules

import "encoding/binary"

// wastes tells whether the plan breaks rule 4: a slot is free, and some set that rule 3 allows
// to add would close an open exposure. It asks only that, so it stops at the first set and does
// not weigh anything.
func (d *Draft) wastes() bool {
	if d.Free() <= 0 {
		return false
	}
	w := &walk{d: d}
	m := d.m
	var targets []uint64 // the releases that would close one of a pair's exposures
	// Deployments that run the same, with the same on the plan and the same exposures, are
	// judged once.
	seen := map[string]bool{}
	var key []byte
	for deployment := range m.in.Deployments {
		if !m.open[deployment] {
			continue
		}
		running := m.in.Deployments[deployment].Running
		key = d.signature(deployment, key[:0])
		for i := range running {
			key = binary.LittleEndian.AppendUint16(key, uint16(len(running[i].Open)))
			for _, o := range running[i].Open {
				key = binary.LittleEndian.AppendUint16(key, uint16(o.Advisory))
			}
		}
		if seen[string(key)] {
			continue
		}
		seen[string(key)] = true
		for i := range running {
			pkg := running[i].Package
			if len(running[i].Open) == 0 || d.planned[deployment*len(m.in.Packages)+pkg] != 0 {
				continue
			}
			targets = append(targets[:0], make([]uint64, m.words(pkg))...)
			for _, o := range running[i].Open {
				or(targets, m.closing(pkg, o.Advisory))
			}
			trim(targets, running[i].Release+1, len(m.in.Packages[pkg].Releases))
			if count(targets) == 0 {
				continue
			}
			if intersect(targets, w.movable(deployment, &running[i])) {
				return true
			}
			if len(m.links[pkg]) == 0 {
				continue
			}
			c := d.choicesOf(deployment)
			if v := c.at[i]; v >= 0 && intersect(targets, c.of(c.dom, v)) {
				if set, _, _ := d.shared(deployment, pkg, targets); set != nil {
					return true
				}
			}
		}
	}
	return false
}
