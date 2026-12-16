package rules

// wastes tells whether the plan breaks rule 4: a slot is free, and some set that rule 3 allows
// to add would close an open exposure. It asks only that, so it stops at the first set and does
// not weigh anything.
func (d *Draft) wastes() bool {
	if d.Free() <= 0 {
		return false
	}
	w := &walk{d: d}
	n := len(d.m.in.Packages)
	for _, p := range d.wantedByWeight() {
		deployment := int(uint32(p.order))
		if d.planned[deployment*n+p.running.Package] != 0 {
			continue
		}
		if set, _ := d.pick(w, deployment, p.running.Package, p.releases); set != nil {
			return true
		}
	}
	return false
}
