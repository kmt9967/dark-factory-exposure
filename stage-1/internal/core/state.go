package core

import (
	"crypto/sha256"
	"slices"
	"strings"

	"exposure/internal/planner"
	"exposure/internal/version"
)

// state is everything the service knows. It changes only through apply; everything else reads.
type state struct {
	day int64 // the highest accepted day

	holders map[tokenHash]caller   // who acts with a token now
	current map[caller]tokenHash   // the one token of each caller
	used    map[tokenHash]struct{} // every token any caller holds or has held

	teams       map[string]struct{}
	deployments []*deployment // in id order
	packages    map[string]*pkg
	packageList []*pkg    // in order of first mention: pkg.index points here
	released    []running // every release in the order it was accepted: release.number points here
	advisories  map[string]*advisory

	planned map[int64]struct{} // the days that have a plan
	// How many plans there are for each day of the week, and their slots together.
	pastPlans [7]int
	pastSlots [7]int64
	answers   map[answerKey]answer

	// Memory that plannerInput uses again for every plan.
	planRunning []planner.Running
	planOpen    []planner.Open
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

// deployment is one deployment as its latest scan and changes left it.
type deployment struct {
	id, team    string
	criticality int
	windows     []int     // as given
	running     []running // in package order
	exposures   []exposure
	lastScan    *int64 // nil before the first scan
}

type running struct {
	pkg     *pkg
	version version.V
}

// exposure is an open exposure of the deployment that holds it. A deployment's exposures are in
// advisory id order.
type exposure struct {
	advisory      *advisory
	slot          int // index of the package in the deployment's running
	opened, fixBy int64
}

// pkg is a package that a release or an advisory has named.
type pkg struct {
	name       string
	index      int         // in state.packageList
	releases   []release   // oldest version first
	advisories []*advisory // in id order: advisory.index points here

	// forPlanner is the package as the planner sees it, or nil when that is out of date. Only
	// the one request being decided may touch it.
	forPlanner  *planner.Package
	insideCells []bool // the memory of forPlanner's Inside
}

type release struct {
	version version.V
	day     int64
	number  int // in state.released
}

type advisory struct {
	id           string
	pkg          *pkg
	index        int // in pkg.advisories
	ranges       []version.Range
	severity     int
	likelihood   int
	published    int64
	exploitedDay *int64 // nil until flagged
}

type answerKey struct {
	caller caller
	key    string
}

// answer is the first response to a key, which every repeat gets again (§12).
type answer struct {
	fingerprint [sha256.Size]byte
	status      int
	body        []byte
}

func newState() *state {
	return &state{
		holders:    map[tokenHash]caller{},
		current:    map[caller]tokenHash{},
		used:       map[tokenHash]struct{}{},
		teams:      map[string]struct{}{},
		packages:   map[string]*pkg{},
		advisories: map[string]*advisory{},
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

// findRelease returns the position of a version among the releases, or the one it would have.
func (p *pkg) findRelease(v version.V) (int, bool) {
	return slices.BinarySearchFunc(p.releases, v, func(r release, v version.V) int {
		return r.version.Compare(v)
	})
}

func (p *pkg) findAdvisory(id string) (int, bool) {
	return slices.BinarySearchFunc(p.advisories, id, func(a *advisory, id string) int {
		return strings.Compare(a.id, id)
	})
}

// covers tells whether the advisory applies to the version (§1, rule 2).
func (a *advisory) covers(v version.V) bool {
	for _, r := range a.ranges {
		if r.Contains(v) {
			return true
		}
	}
	return false
}

// slotOf returns the index in running of the package, if the deployment runs it.
func (d *deployment) slotOf(name string) (int, bool) {
	return slices.BinarySearchFunc(d.running, name, func(r running, name string) int {
		return strings.Compare(r.pkg.name, name)
	})
}
