package core

import (
	"cmp"
	"crypto/sha256"
	"slices"
	"strings"

	"exposure/internal/core/journal"
	"exposure/internal/rules"
	"exposure/internal/version"
)

// state is everything the service knows. It changes only through apply; everything else reads.
type state struct {
	day int64 // the highest accepted day
	// floor is the earliest day that can be read. It is above 0 after the service took over what
	// an earlier stage had stored, which cannot be asked about days before that; pastKnown tells
	// that nothing of the kind is still to be decided.
	floor     int64
	pastKnown bool

	holders map[tokenHash]caller   // who acts with a token now
	current map[caller]tokenHash   // the one token of each caller
	used    map[tokenHash]struct{} // every token any caller holds or has held

	teams       map[string]struct{}
	deployments []*deployment // in id order
	packages    []*pkg        // in order of their names: pkg.index points here
	released    []*release    // in the order they were accepted: release.number points here
	advisories  []*advisory   // in id order: advisory.place points here
	published   []*advisory   // in the order they were accepted: advisory.number points here

	planned map[int64]struct{} // the days that have a plan
	// How many plans there are for each day of the week, and their slots together.
	pastPlans [7]int
	pastSlots [7]int64
	answers   map[answerKey]answer

	// What plans found out that later ones can use. It tells by the revisions of the packages
	// what still holds, so nothing has to be dropped from it here.
	planMemory *rules.Memory
	revisions  uint64 // the last one given

	// planFleet is what plannerFleet returned, or nil when something but a plan was accepted
	// since. The others are memory that it uses again.
	planFleet   *rules.Input
	planRunning []rules.Running
	planOpen    []rules.Open

	// Memory that rescan uses again for every scan.
	scanned rescanned
}

// caller names who makes a request, independent of the token it uses.
type caller string

const (
	feed    caller = "feed"
	scanner caller = "scanner"
	ops     caller = "ops"
)

const teamPrefix = "team/"

func teamCaller(id string) caller { return teamPrefix + caller(id) }

// team returns the team's id when the caller is a team.
func (c caller) team() (id string, ok bool) { return strings.CutPrefix(string(c), teamPrefix) }

// tokenHash stands for a token, so that neither the journal nor an export reveals one.
type tokenHash [sha256.Size]byte

func hashToken(token string) tokenHash { return sha256.Sum256([]byte(token)) }

// deployment is one deployment, now and on the days before. See history.go for the latter.
type deployment struct {
	id, team  string
	exposures []exposure // open now
	freezes   []span

	settings []settings // at least the reset's
	scans    []scan
	closings []closing // in the order of the days they closed
}

// running is a release that a deployment runs.
type running struct {
	release *release
	version string // as the latest scan wrote it, which may differ from the release's text
}

// exposure is an open exposure of the deployment that holds it. A deployment's exposures are in
// advisory id order.
type exposure struct {
	advisory      *advisory
	slot          int // index of the package in what the deployment runs
	opened, fixBy int64
}

// pkgName is what makes a package: the same name in two ecosystems is two packages.
type pkgName struct {
	ecosystem version.Ecosystem
	name      string
}

// compare orders packages by ecosystem name, then by package name.
func (n pkgName) compare(m pkgName) int {
	return cmp.Or(cmp.Compare(n.ecosystem, m.ecosystem), cmp.Compare(n.name, m.name))
}

func (n pkgName) String() string { return string(n.ecosystem) + " " + n.name }

// pkg is a package that a release, a requirement or an advisory has named.
type pkg struct {
	pkgName
	index      int         // in state.packages
	releases   []*release  // oldest version first: release.index points here
	advisories []*advisory // in id order: advisory.index points here
	requiredBy []*requirement

	// forPlanner is the package as the planner sees it, or nil when that is out of date. Only
	// the one request being decided may touch it.
	forPlanner *rules.Package
	// The memory of forPlanner's Inside and Requires.
	insideCells  []bool
	requireCells []rules.Requirement
}

type release struct {
	pkg     *pkg
	version version.V
	index   int // in pkg.releases
	number  int // in state.released
	day     int64
	yanked  bool

	requires []*requirement // as listed
}

type advisory struct {
	id           string
	pkg          *pkg
	index        int             // in pkg.advisories
	place        int             // in state.advisories
	number       int32           // in state.published
	ranges       []version.Range // as published
	stretches    []stretch       // the releases in each of the ranges
	severity     int
	likelihood   int
	published    int64
	exploitedDay *int64 // nil until flagged
}

// stretch is the releases of a package from index from up to, but not including, index to.
// Releases are kept in order, so the ones inside a range are always such a stretch, and asking
// for one is a comparison of two integers rather than of versions.
type stretch struct{ from, to int }

type answerKey struct {
	caller caller
	key    string
}

// answer is the first response to a key, which every repeat gets again (§12).
// The body stays in the journal, which holds it compressed: the answers of a quarter are larger
// than all the rest of the state.
type answer struct {
	fingerprint [sha256.Size]byte
	status      int
	body        journal.Place
	pieces      bool // as in record
}

// read returns a function that reads the body, which can run without a lock.
func (a answer) read(from *journal.Journal) func() ([]byte, error) {
	stored := from.Find(a.body)
	if !a.pieces {
		return stored
	}
	return func() ([]byte, error) {
		data, err := stored()
		if err != nil {
			return nil, err
		}
		body, err := unpack(data)
		if err != nil {
			return nil, err
		}
		return body.join(), nil
	}
}

func newState() *state {
	return &state{
		planMemory: rules.NewMemory(),
		holders:    map[tokenHash]caller{},
		current:    map[caller]tokenHash{},
		used:       map[tokenHash]struct{}{},
		teams:      map[string]struct{}{},
		planned:    map[int64]struct{}{},
		answers:    map[answerKey]answer{},
	}
}

// callerOf returns who acts with the token.
func (s *state) callerOf(token string) (caller, bool) {
	if token == "" {
		return "", false
	}
	who, ok := s.holders[hashToken(token)]
	return who, ok
}

func (s *state) deployment(id string) *deployment {
	i, found := slices.BinarySearchFunc(s.deployments, id, func(d *deployment, id string) int {
		return strings.Compare(d.id, id)
	})
	if !found {
		return nil
	}
	return s.deployments[i]
}

// findPackage returns the position of a package, or the one it would have.
func (s *state) findPackage(name pkgName) (int, bool) {
	return slices.BinarySearchFunc(s.packages, name, func(p *pkg, name pkgName) int {
		return p.compare(name)
	})
}

// release returns the released version that is the same as v, or nil.
func (s *state) release(name pkgName, v version.V) *release {
	if i, known := s.findPackage(name); known {
		if at, released := s.packages[i].findRelease(v); released {
			return s.packages[i].releases[at]
		}
	}
	return nil
}

// findRelease returns the position of a version among the releases, or the one it would have.
func (p *pkg) findRelease(v version.V) (int, bool) {
	return slices.BinarySearchFunc(p.releases, v, func(r *release, v version.V) int {
		return r.version.Compare(v)
	})
}

// findAdvisory returns the index of the advisory among some in id order, or the one it would
// have.
func findAdvisory(advisories []*advisory, id string) (int, bool) {
	return slices.BinarySearchFunc(advisories, id, func(a *advisory, id string) int {
		return strings.Compare(a.id, id)
	})
}

// nextRevision returns a number that was never given before.
func (s *state) nextRevision() uint64 {
	s.revisions++
	return s.revisions
}

// advisory returns the advisory with the id, or nil.
func (s *state) advisory(id string) *advisory {
	if at, known := findAdvisory(s.advisories, id); known {
		return s.advisories[at]
	}
	return nil
}

// stretchOf returns the releases inside a range.
func (p *pkg) stretchOf(r version.Range) stretch {
	inside := stretch{0, len(p.releases)}
	if r.Introduced != nil {
		inside.from, _ = p.findRelease(*r.Introduced)
	}
	if r.Fixed != nil {
		inside.to, _ = p.findRelease(*r.Fixed)
	}
	return inside
}

// makeRoom moves the stretch of a range for a release that was just put among the others. An end
// at the very place of the new release moves when the release is older than that bound.
func (s *stretch) makeRoom(r version.Range, added *release) {
	if r.Introduced != nil && (s.from > added.index ||
		s.from == added.index && added.version.Compare(*r.Introduced) < 0) {
		s.from++
	}
	if r.Fixed == nil || s.to > added.index ||
		s.to == added.index && added.version.Compare(*r.Fixed) < 0 {
		s.to++
	}
}

// covers tells whether the advisory applies to a release of its package (§1, rule 2).
func (a *advisory) covers(r *release) bool {
	for _, s := range a.stretches {
		if s.from <= r.index && r.index < s.to {
			return true
		}
	}
	return false
}

// slotOf returns the index of the package in what a deployment runs, if it runs it.
func slotOf(runs []running, p *pkg) (int, bool) {
	return slices.BinarySearchFunc(runs, p.index, func(r running, index int) int {
		return cmp.Compare(r.release.pkg.index, index)
	})
}
