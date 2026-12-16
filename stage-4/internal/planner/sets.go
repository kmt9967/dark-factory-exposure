package planner

import "slices"

// A requirement can make an upgrade wait for others on the same deployment, so what a slot buys
// is a set of upgrades that rule 3 allows together. The search starts from one upgrade that
// gains by itself and mends what it breaks: either the required package moves into the range,
// or the package that requires it moves to another release. Each is tried for every target.

const (
	mostMoves = 4  // upgrades of one set
	setSteps  = 40 // states that the search for the sets of one upgrade looks at
)

// searchSteps bounds the states looked at each time the slots are spent.
const searchSteps = 150000

// host is a deployment as the growing plan leaves it.
type host struct {
	running []Running
	at      []int   // by running package: the release after the plan
	taken   []int   // the target chosen for it, -1 for none
	pairs   []*pair // nil when it cannot be upgraded today
	place   []int32 // by package: its index in running, -1 when the deployment does not run it
	holders [][]int32
	part    []int32   // the running packages that requirements connect share a part
	sets    [][]int32 // by part: indexes of the sets in play
}

// change is one upgrade of a set: a running package of the host and the target it moves to.
type change struct{ running, target int }

// set is a set of upgrades of one deployment that rule 3 allows together.
type set struct {
	host    int
	changes []change
	value   float64
	missing bundle // the releases of shared packages it needs a slot for
	slots   int
	dead    bool
}

// newHosts prepares the deployments that can be upgraded today.
func newHosts(in *Input, packages []judged) []*host {
	hosts := make([]*host, len(in.Deployments))
	for p := range packages {
		for i := range packages[p].pairs {
			q := &packages[p].pairs[i]
			h := hosts[q.deployment]
			if h == nil {
				h = newHost(in, &in.Deployments[q.deployment])
				hosts[q.deployment] = h
			}
			h.pairs[h.place[p]] = q
		}
	}
	for _, h := range hosts {
		if h != nil {
			h.connect(in, packages)
		}
	}
	return hosts
}

func newHost(in *Input, d *Deployment) *host {
	n := len(d.Running)
	h := &host{running: d.Running, at: make([]int, n), taken: make([]int, n), pairs: make([]*pair, n),
		place: make([]int32, len(in.Packages)), holders: make([][]int32, n), part: make([]int32, n)}
	for p := range h.place {
		h.place[p] = -1
	}
	for r := range d.Running {
		h.at[r], h.taken[r], h.part[r] = d.Running[r].Release, -1, int32(r)
		h.place[d.Running[r].Package] = int32(r)
	}
	h.sets = make([][]int32, n)
	return h
}

// connect finds for every running package which others may require it, now or after an upgrade.
func (h *host) connect(in *Input, packages []judged) {
	for r := range h.running {
		p := h.running[r].Package
		h.note(in, r, h.at[r])
		if h.pairs[r] == nil {
			continue
		}
		for _, target := range packages[p].future.targets {
			if target > h.at[r] {
				h.note(in, r, target)
			}
		}
	}
	for r := range h.part {
		h.part[r] = h.root(int32(r))
	}
}

func (h *host) note(in *Input, r, release int) {
	for _, q := range in.Packages[h.running[r].Package].Releases[release].Requires {
		if q.Package < 0 || h.place[q.Package] < 0 {
			continue
		}
		needed := h.place[q.Package]
		if !slices.Contains(h.holders[needed], int32(r)) {
			h.holders[needed] = append(h.holders[needed], int32(r))
			h.part[h.root(needed)] = h.root(int32(r))
		}
	}
}

func (h *host) root(r int32) int32 {
	for h.part[r] != r {
		r = h.part[r]
	}
	return r
}

// search looks for the sets of one host.
type search struct {
	in       *Input
	packages []judged
	h        *host
	chosen   []change
	steps    int // left for the set that is being mended
	total    int // left for all that is still to be looked at
	found    [][]change
	cut      bool // a limit ended a search, so there may be sets that were not found
}

// around returns the sets that gain in one part of the host, each found once.
func (s *search) around(h *host, part int32) [][]change {
	s.h, s.found = h, s.found[:0]
	for r := range h.running {
		if h.part[r] != part || h.pairs[r] == nil {
			continue
		}
		for t := range s.packages[h.running[r].Package].future.targets {
			if s.gain(change{r, t}) > 0 {
				s.steps = setSteps
				s.try(change{r, t})
			}
		}
	}
	return s.found
}

// gain is what the change adds to what was chosen for the package before.
func (s *search) gain(c change) float64 {
	q := s.h.pairs[c.running]
	if s.packages[s.h.running[c.running].Package].future.targets[c.target] <= s.h.running[c.running].Release {
		return 0
	}
	if t := s.h.taken[c.running]; t >= 0 {
		return q.value[c.target] - q.value[t]
	}
	return q.value[c.target]
}

// try adds the change to the chosen ones and mends what is broken then.
func (s *search) try(c change) {
	h := s.h
	target := s.packages[h.running[c.running].Package].future.targets[c.target]
	if target <= h.running[c.running].Release || target == h.at[c.running] {
		return
	}
	if s.steps <= 0 || s.total <= 0 {
		s.cut = true
		return
	}
	s.steps--
	s.total--
	before := h.at[c.running]
	h.at[c.running] = target
	s.chosen = append(s.chosen, c)
	holder, broken, all := s.broken()
	switch {
	case all:
		s.keep()
	case len(s.chosen) < mostMoves:
		if broken.Package >= 0 && h.place[broken.Package] >= 0 {
			needed := int(h.place[broken.Package])
			if s.free(needed) {
				for t, release := range s.packages[broken.Package].future.targets {
					if release >= broken.From && release < broken.To {
						s.try(change{needed, t})
					}
				}
			}
		}
		if s.free(holder) {
			for t := range s.packages[h.running[holder].Package].future.targets {
				s.try(change{holder, t})
			}
		}
	default:
		s.cut = true
	}
	s.chosen = s.chosen[:len(s.chosen)-1]
	h.at[c.running] = before
}

// free says whether the set may still move a running package.
func (s *search) free(r int) bool {
	if s.h.pairs[r] == nil {
		return false
	}
	for _, c := range s.chosen {
		if c.running == r {
			return false
		}
	}
	return true
}

// broken returns a requirement of or on a chosen package that does not hold, and the running
// package that has it; all is true when every one holds.
func (s *search) broken() (holder int, broken Requirement, all bool) {
	h := s.h
	for _, c := range s.chosen {
		for _, q := range s.requires(c.running) {
			if !h.holds(q) {
				return c.running, q, false
			}
		}
		for _, r := range h.holders[c.running] {
			for _, q := range s.requires(int(r)) {
				if q.Package == h.running[c.running].Package && !h.holds(q) {
					return int(r), q, false
				}
			}
		}
	}
	return 0, Requirement{}, true
}

func (s *search) requires(r int) []Requirement {
	return s.in.Packages[s.h.running[r].Package].Releases[s.h.at[r]].Requires
}

func (h *host) holds(q Requirement) bool {
	if q.Package < 0 || h.place[q.Package] < 0 {
		return false
	}
	release := h.at[h.place[q.Package]]
	return release >= q.From && release < q.To
}

// keep records the chosen changes when they gain together and are new.
func (s *search) keep() {
	value := 0.0
	for _, c := range s.chosen {
		value += s.gain(c)
	}
	if value <= 0 {
		return
	}
	changes := slices.Clone(s.chosen)
	slices.SortFunc(changes, func(a, b change) int { return a.running - b.running })
	for _, f := range s.found {
		if slices.Equal(f, changes) {
			return
		}
	}
	s.found = append(s.found, changes)
}
