package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"exposure/internal/version"
)

// The stored form of what happened. The state is nothing but these events applied in order, so
// this form must stay readable: fields may be added, never renamed or given another meaning.

// event is one accepted change. Exactly one field is set.
type event struct {
	Reset     *resetEvent     `json:"reset,omitempty"`
	Release   *releaseEvent   `json:"release,omitempty"`
	Advisory  *advisoryEvent  `json:"advisory,omitempty"`
	Exploited *exploitedEvent `json:"exploited,omitempty"`
	Scan      *scanEvent      `json:"scan,omitempty"`
	Change    *changeEvent    `json:"change,omitempty"`
	Token     *tokenEvent     `json:"token,omitempty"`
	Plan      *planEvent      `json:"plan,omitempty"`
	Yank      *yankEvent      `json:"yank,omitempty"`
	Freeze    *freezeEvent    `json:"freeze,omitempty"`
	Floor     *floorEvent     `json:"floor,omitempty"`
	Amend     *amendEvent     `json:"amend,omitempty"`
	Withdraw  *withdrawEvent  `json:"withdraw,omitempty"`
	Accept    *acceptEvent    `json:"accept,omitempty"`
	Mark      *markEvent      `json:"mark,omitempty"`
}

// packageRef names a package in an event.
type packageRef struct {
	// Ecosystem is empty in what stage 1 of the service wrote: all its packages are plain.
	Ecosystem version.Ecosystem `json:"ecosystem,omitempty"`
	Package   string            `json:"package"`
}

func refTo(n pkgName) packageRef { return packageRef{n.ecosystem, n.name} }

func (r packageRef) name() (pkgName, error) {
	if r.Ecosystem == "" {
		return pkgName{version.Plain, r.Package}, nil
	}
	if _, known := version.ParseEcosystem(string(r.Ecosystem)); !known {
		return pkgName{}, fmt.Errorf("unknown ecosystem %q", r.Ecosystem)
	}
	return pkgName{r.Ecosystem, r.Package}, nil
}

type resetEvent struct {
	Tokens      []tokenGrant      `json:"tokens"`
	Deployments []deploymentEntry `json:"deployments"`
	// Past tells that every day since this reset can be read. Stages 1 and 2 of the service,
	// which had no such reads, did not write it. What follows their resets has a floorEvent,
	// written when a later stage took it over.
	Past bool `json:"past,omitempty"`
	// Late tells that scans since this reset could come late. Stages 1 to 3 did not write it, and
	// what follows their resets has a markEvent.
	Late bool `json:"late,omitempty"`
}

// floorEvent says that days before Day cannot be read.
type floorEvent struct {
	Day int64 `json:"day"`
}

// markEvent says that an earlier stage, which took no late scans, stored all up to Day.
type markEvent struct {
	Day int64 `json:"day"`
}

// tokenGrant says which caller a token acts as.
type tokenGrant struct {
	Caller caller `json:"caller"`
	Hash   []byte `json:"hash"`
}

type deploymentEntry struct {
	ID          string `json:"id"`
	Team        string `json:"team"`
	Criticality int    `json:"criticality"`
	Windows     []int  `json:"windows"`
}

// Versions are stored as they were written: only with the ecosystem of their package do they
// mean something.

type releaseEvent struct {
	packageRef
	Version  string         `json:"version"`
	Day      int64          `json:"day"`
	Requires []requireEntry `json:"requires,omitempty"`
}

// requireEntry is a requirement on a package of the release's ecosystem.
type requireEntry struct {
	Package string     `json:"package"`
	Range   rangeEntry `json:"range"`
}

type advisoryEvent struct {
	ID string `json:"id"`
	packageRef
	Ranges     []rangeEntry `json:"ranges"`
	Severity   int          `json:"severity"`
	Likelihood int          `json:"likelihood"`
	Day        int64        `json:"day"`
}

// rangeEntry is a range of versions; a null bound is open.
type rangeEntry struct {
	Introduced *string `json:"introduced"`
	Fixed      *string `json:"fixed"`
}

func storedRanges(ranges []version.Range) []rangeEntry {
	out := make([]rangeEntry, len(ranges))
	for i, r := range ranges {
		out[i] = storedRange(r)
	}
	return out
}

func storedRange(r version.Range) rangeEntry {
	text := func(v *version.V) *string {
		if v == nil {
			return nil
		}
		s := v.String()
		return &s
	}
	return rangeEntry{text(r.Introduced), text(r.Fixed)}
}

func parseRange(e version.Ecosystem, stored rangeEntry) (version.Range, error) {
	var problems error
	parse := func(text *string) *version.V {
		if text == nil {
			return nil
		}
		v, err := version.Parse(e, *text)
		problems = errors.Join(problems, err)
		return &v
	}
	return version.Range{Introduced: parse(stored.Introduced), Fixed: parse(stored.Fixed)}, problems
}

func parseRanges(e version.Ecosystem, stored []rangeEntry) ([]version.Range, error) {
	out := make([]version.Range, len(stored))
	var problems error
	for i := range stored {
		r, err := parseRange(e, stored[i])
		out[i], problems = r, errors.Join(problems, err)
	}
	return out, problems
}

type exploitedEvent struct {
	Advisory string `json:"advisory"`
	Day      int64  `json:"day"`
	Since    *int64 `json:"since,omitempty"` // Day when there is none
}

// amendEvent has at least one of Ranges and Severity.
type amendEvent struct {
	Advisory string       `json:"advisory"`
	Ranges   []rangeEntry `json:"ranges,omitempty"`
	Severity *int         `json:"severity,omitempty"`
	Day      int64        `json:"day"`
}

type withdrawEvent struct {
	Advisory string `json:"advisory"`
	Day      int64  `json:"day"`
}

// acceptEvent accepts the risk of an exposure from Day to Until.
type acceptEvent struct {
	Deployment string `json:"deployment"`
	Advisory   string `json:"advisory"`
	Until      int64  `json:"until"`
	Day        int64  `json:"day"`
}

// scanEvent names each package and version by the number of its release: 0 for the first release
// after the reset, 1 for the second. Scans are nearly all of a journal, and with names they made
// a start and an import several times slower.
type scanEvent struct {
	Deployment string  `json:"deployment"`
	Day        int64   `json:"day"`
	Releases   numbers `json:"releases"` // in package order

	// Written is the text the scan gave for each version, joined by spaces; nothing between two
	// spaces is the release's own text. It is empty when they all are the releases' own. The
	// record holds it outside its JSON, see record.Written.
	Written string `json:"-"`
}

// numbers is a list of integers that is read without encoding/json, which spends more
// time on them than a start or an import spends on all the rest.
type numbers []int

func (n *numbers) UnmarshalJSON(list []byte) error {
	text := strings.Trim(string(list), "[] \t\r\n")
	*n = (*n)[:0]
	if text == "" || text == "null" {
		return nil
	}
	for one := range strings.SplitSeq(text, ",") {
		number, err := strconv.Atoi(strings.TrimSpace(one))
		if err != nil {
			return err
		}
		*n = append(*n, number)
	}
	return nil
}

type changeEvent struct {
	Deployment  string `json:"deployment"`
	Day         int64  `json:"day"`
	Criticality int    `json:"criticality,omitempty"` // 0 when not changed
	Windows     []int  `json:"windows,omitempty"`     // empty when not changed
}

type tokenEvent struct {
	tokenGrant
	Day int64 `json:"day"`
}

// planEvent stores the upgrades as decided, so a restart never asks the planner again. Stage 1
// of the service wrote them out under "upgrades", as objects with deployment, package and
// version; nothing reads those any more.
type planEvent struct {
	Day   int64 `json:"day"`
	Slots int   `json:"slots"`
	// Moves holds two numbers for each upgrade: the deployment's place among all deployments in
	// id order, and the number of the release it moves to.
	Moves numbers `json:"moves"`

	// answer is the body of the response. It is only there while the plan is being made: the
	// record holds it as its Body.
	answer *pieces
}

// yankEvent names the release by its number, as a scan does.
type yankEvent struct {
	Release int   `json:"release"`
	Day     int64 `json:"day"`
}

type freezeEvent struct {
	Deployment string `json:"deployment"`
	From       int64  `json:"from"`
	Until      int64  `json:"until"`
	Day        int64  `json:"day"`
}

// record is one entry of the journal: an answered request, with what it changed, or a reset.
type record struct {
	Caller      caller `json:"caller,omitempty"` // empty for a reset
	Key         string `json:"key,omitempty"`
	Fingerprint []byte `json:"fingerprint,omitempty"`
	Status      int    `json:"status,omitempty"`
	Event       *event `json:"event,omitempty"` // nil when the request was refused

	// What can be long follows the JSON line rather than being part of it, because JSON is slow
	// to read: first Written bytes of a scan's version texts, then the answer, byte for byte.
	Written int    `json:"written,omitempty"`
	Body    []byte `json:"-"`
	// Pieces tells that Body is the answer as pieces.pack stores it, and not the answer itself.
	Pieces bool `json:"pieces,omitempty"`
}

// encodeHead returns the stored form of a record up to its Body, which follows as it is.
func encodeHead(r *record) ([]byte, error) {
	written := ""
	if r.Event != nil && r.Event.Scan != nil {
		written = r.Event.Scan.Written
	}
	r.Written = len(written)
	head, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	head = append(head, '\n') // JSON escapes line breaks, so the first one ends the head
	return append(head, written...), nil
}

// decodeRecord reads a record. Its Body shares memory with data.
func decodeRecord(data []byte) (*record, error) {
	head, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok {
		return nil, errors.New("a record without an end of its head")
	}
	r := &record{}
	if err := json.Unmarshal(head, r); err != nil {
		return nil, err
	}
	if r.Written != 0 {
		if r.Event == nil || r.Event.Scan == nil || r.Written < 0 || r.Written > len(rest) {
			return nil, errors.New("a record with version texts that are not there")
		}
		r.Event.Scan.Written, rest = string(rest[:r.Written]), rest[r.Written:]
	}
	r.Body = rest
	return r, nil
}
