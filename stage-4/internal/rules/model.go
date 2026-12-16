package rules

import (
	"math"
	"math/bits"
	"slices"
)

// model is an Input with the indexes the rules are read through. Sets of releases are bitsets,
// so that a whole package is judged in a few words. Tables that only some plans need are built
// when they are first asked for.
type model struct {
	in    *Input
	pos   []int32    // by deployment and package: the index into Running plus one
	open  []bool     // by deployment: a plan for the day may upgrade it
	links [][]int    // by package: those that a requirement, of either, ties it to
	needs [][]need   // by package: what its releases require
	row   []int32    // by package: where its row of edge begins, plus one; 0 if it asks nothing
	edge  []int32    // by holder's row and required package: the index into needs[holder] plus one
	fit   [][]uint64 // by package: the releases some plan could move to

	outside [][][]uint64 // by package and advisory, see closing
}

// need is what the releases of one package, the holder, require of another.
type need struct {
	pkg      int
	from, to []int32    // by release of the holder; everything, also -1, where it asks nothing
	rows     [][]uint64 // see met
}

func index(in *Input) *model {
	n := len(in.Packages)
	m := &model{in: in, pos: make([]int32, len(in.Deployments)*n), open: make([]bool, len(in.Deployments)),
		links: make([][]int, n), needs: make([][]need, n), row: make([]int32, n),
		fit: make([][]uint64, n), outside: make([][][]uint64, n)}
	for d := range in.Deployments {
		m.open[d] = in.Deployments[d].OpenOn(in.Day)
		for i := range in.Deployments[d].Running {
			m.pos[d*n+in.Deployments[d].Running[i].Package] = int32(i + 1)
		}
	}
	for p := range in.Packages {
		releases := in.Packages[p].Releases
		m.fit[p] = make([]uint64, m.words(p))
		for r := range releases {
			fits := !releases[r].Yanked
			for _, q := range releases[r].Requires {
				if q.Package < 0 || q.Package == p {
					fits = fits && q.Package == p
					continue
				}
				from, to := max(q.From, 0), min(q.To, len(in.Packages[q.Package].Releases))
				fits = fits && from < to // or no version there is would do
				if m.row[p] == 0 {       // rows only for packages that ask: most ask nothing
					m.row[p] = int32(len(m.edge) + 1)
					m.edge = append(m.edge, make([]int32, n)...)
				}
				at := int(m.row[p]) - 1 + q.Package
				k := m.edge[at]
				if k == 0 {
					nd := need{pkg: q.Package, from: make([]int32, len(releases)), to: make([]int32, len(releases))}
					for i := range releases {
						nd.from[i], nd.to[i] = -1, math.MaxInt32
					}
					m.needs[p] = append(m.needs[p], nd)
					k = int32(len(m.needs[p]))
					m.edge[at] = k
					if m.requires(q.Package, p) == nil {
						m.links[p] = append(m.links[p], q.Package)
						m.links[q.Package] = append(m.links[q.Package], p)
					}
				}
				m.needs[p][k-1].from[r], m.needs[p][k-1].to[r] = int32(from), int32(to)
			}
			if fits {
				put(m.fit[p], r)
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

// requires returns what the releases of holder require of pkg, or nil.
func (m *model) requires(holder, pkg int) *need {
	if row := m.row[holder]; row != 0 {
		if k := m.edge[int(row)-1+pkg]; k != 0 {
			return &m.needs[holder][k-1]
		}
	}
	return nil
}

func (nd *need) accepts(release, version int) bool {
	return int(nd.from[release]) <= version && version < int(nd.to[release])
}

// met returns the releases of the holder that are satisfied with the required package at the
// version, -1 for a package that is not run.
func (m *model) met(holder int, nd *need, version int) []uint64 {
	if nd.rows == nil {
		nd.rows = make([][]uint64, len(m.in.Packages[nd.pkg].Releases)+1)
	}
	row := nd.rows[version+1]
	if row == nil {
		row = make([]uint64, m.words(holder))
		for r := range nd.from {
			if nd.accepts(r, version) {
				put(row, r)
			}
		}
		nd.rows[version+1] = row
	}
	return row
}

// closing returns the releases that close an exposure to the advisory: outside its ranges and
// not yanked.
func (m *model) closing(pkg, advisory int) []uint64 {
	if m.outside[pkg] == nil {
		m.outside[pkg] = make([][]uint64, len(m.in.Packages[pkg].Advisories))
	}
	set := m.outside[pkg][advisory]
	if set == nil {
		releases, inside := m.in.Packages[pkg].Releases, m.in.Packages[pkg].Advisories[advisory].Inside
		set = make([]uint64, m.words(pkg))
		for r := range releases {
			if !inside[r] && !releases[r].Yanked {
				put(set, r)
			}
		}
		m.outside[pkg][advisory] = set
	}
	return set
}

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

func and(a, b []uint64) {
	for i := range a {
		a[i] &= b[i]
	}
}

func or(a, b []uint64) {
	for i := range a {
		a[i] |= b[i]
	}
}

// span is the bits of word w that stand for releases in [from, to).
func span(w, from, to int) uint64 {
	lo, hi := max(from-w*64, 0), min(to-w*64, 64)
	if lo >= hi {
		return 0
	}
	return (^uint64(0) >> (64 - hi)) &^ (1<<lo - 1)
}

// trim removes the releases outside [from, to).
func trim(set []uint64, from, to int) {
	for w := range set {
		set[w] &= span(w, from, to)
	}
}

// first is the lowest member of both sets, or -1.
func first(a, b []uint64) int {
	for i := range a {
		if w := a[i] & b[i]; w != 0 {
			return i*64 + bits.TrailingZeros64(w)
		}
	}
	return -1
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

func (q Requirement) accepts(release int) bool { return release >= q.From && release < q.To }
