package rules

import (
	"math/bits"
	"slices"
)

// model is an Input with the indexes the rules are read through. Tables that only some plans
// need are built when they are first asked for.
type model struct {
	in     *Input
	pos    []int32          // by deployment and package: the index into Running plus one
	links  [][]int          // by package: those that a requirement, of either, ties it to
	open   []bool           // by deployment: a plan for the day may upgrade it
	next   [][][]int32      // see closing
	compat map[int][]uint64 // see compatible
}

func index(in *Input) *model {
	n := len(in.Packages)
	m := &model{in: in, pos: make([]int32, len(in.Deployments)*n), links: make([][]int, n),
		open: make([]bool, len(in.Deployments)), next: make([][][]int32, n)}
	for d := range in.Deployments {
		m.open[d] = in.Deployments[d].OpenOn(in.Day)
		for i := range in.Deployments[d].Running {
			m.pos[d*n+in.Deployments[d].Running[i].Package] = int32(i + 1)
		}
	}
	linked := make([]bool, n*n)
	for p := range in.Packages {
		for r := range in.Packages[p].Releases {
			for _, q := range in.Packages[p].Releases[r].Requires {
				if q.Package >= 0 && q.Package != p && !linked[p*n+q.Package] {
					linked[p*n+q.Package], linked[q.Package*n+p] = true, true
					m.links[p] = append(m.links[p], q.Package)
					m.links[q.Package] = append(m.links[q.Package], p)
				}
			}
		}
	}
	for p := range m.links {
		slices.Sort(m.links[p])
	}
	return m
}

// runs returns what the deployment runs of the package, or nil. The package may be -1.
func (m *model) runs(deployment, pkg int) *Running {
	if pkg < 0 {
		return nil
	}
	i := m.pos[deployment*len(m.in.Packages)+pkg]
	if i == 0 {
		return nil
	}
	return &m.in.Deployments[deployment].Running[i-1]
}

// closing returns the oldest release from index from on that closes an exposure to the
// advisory (it lies outside its ranges and is not yanked), or -1.
func (m *model) closing(pkg, advisory, from int) int {
	if m.next[pkg] == nil {
		m.next[pkg] = make([][]int32, len(m.in.Packages[pkg].Advisories))
	}
	next := m.next[pkg][advisory]
	if next == nil {
		releases, inside := m.in.Packages[pkg].Releases, m.in.Packages[pkg].Advisories[advisory].Inside
		next = make([]int32, len(releases)+1)
		next[len(releases)] = -1
		for r := len(releases) - 1; r >= 0; r-- {
			next[r] = next[r+1]
			if !inside[r] && !releases[r].Yanked {
				next[r] = int32(r)
			}
		}
		m.next[pkg][advisory] = next
	}
	if from >= len(next) {
		return -1
	}
	return int(next[from])
}

// requirementOn returns what the release requires of the package, if anything.
func requirementOn(r *Release, pkg int) (Requirement, bool) {
	for _, q := range r.Requires {
		if q.Package == pkg {
			return q, true
		}
	}
	return Requirement{}, false
}

func (q Requirement) accepts(release int) bool { return release >= q.From && release < q.To }

// words is how many words a bitset of the package's releases takes.
func (m *model) words(pkg int) int { return (len(m.in.Packages[pkg].Releases) + 63) / 64 }

func has(set []uint64, i int) bool { return set[i/64]&(1<<(i%64)) != 0 }
func put(set []uint64, i int)      { set[i/64] |= 1 << (i % 64) }
func drop(set []uint64, i int)     { set[i/64] &^= 1 << (i % 64) }

func intersect(a, b []uint64) bool {
	for i := range a {
		if a[i]&b[i] != 0 {
			return true
		}
	}
	return false
}

func count(set []uint64) int {
	n := 0
	for _, w := range set {
		n += bits.OnesCount64(w)
	}
	return n
}

// each calls visit with every member of the set in ascending order until it returns false.
func each(set []uint64, visit func(int) bool) {
	for i, w := range set {
		for ; w != 0; w &= w - 1 {
			if !visit(i*64 + bits.TrailingZeros64(w)) {
				return
			}
		}
	}
}

// compatible returns, for every release x of package h, the releases of package q that may run
// beside it when either of the two is upgraded: the requirements of both on each other hold.
// Row x starts at x*words(q).
func (m *model) compatible(h, q int) []uint64 {
	key := h*len(m.in.Packages) + q
	if table, ok := m.compat[key]; ok {
		return table
	}
	mine, theirs := m.in.Packages[h].Releases, m.in.Packages[q].Releases
	w := m.words(q)
	table := make([]uint64, len(mine)*w)
	for x := range mine {
		from, to := 0, len(theirs)
		if need, ok := requirementOn(&mine[x], q); ok {
			from, to = max(need.From, 0), min(need.To, len(theirs))
		}
		for y := from; y < to; y++ {
			put(table[x*w:(x+1)*w], y)
		}
	}
	for y := range theirs {
		need, ok := requirementOn(&theirs[y], h)
		if !ok {
			continue
		}
		for x := range mine {
			if !need.accepts(x) {
				drop(table[x*w:(x+1)*w], y)
			}
		}
	}
	if m.compat == nil {
		m.compat = map[int][]uint64{}
	}
	m.compat[key] = table
	return table
}
