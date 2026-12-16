package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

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
	Version string `json:"version"`
	Day     int64  `json:"day"`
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
	text := func(v *version.V) *string {
		if v == nil {
			return nil
		}
		s := v.String()
		return &s
	}
	stored := make([]rangeEntry, len(ranges))
	for i, r := range ranges {
		stored[i] = rangeEntry{text(r.Introduced), text(r.Fixed)}
	}
	return stored
}

func parseRanges(e version.Ecosystem, stored []rangeEntry) ([]version.Range, error) {
	var problems error
	parse := func(text *string) *version.V {
		if text == nil {
			return nil
		}
		v, err := version.Parse(e, *text)
		problems = errors.Join(problems, err)
		return &v
	}
	ranges := make([]version.Range, len(stored))
	for i, r := range stored {
		ranges[i] = version.Range{Introduced: parse(r.Introduced), Fixed: parse(r.Fixed)}
	}
	return ranges, problems
}

type exploitedEvent struct {
	Advisory string `json:"advisory"`
	Day      int64  `json:"day"`
}

// scanEvent names each package and version by the number of its release: 0 for the first release
// after the reset, 1 for the second. Scans are nearly all of a journal, and with names they made
// a start and an import several times slower.
type scanEvent struct {
	Deployment string `json:"deployment"`
	Day        int64  `json:"day"`
	Releases   []int  `json:"releases"` // in package order
	// Written is the text the scan gave for each version, "" where that is the release's own.
	// It is absent when they all are.
	Written []string `json:"written,omitempty"`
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

// planEvent stores the upgrades as decided, so a restart never asks the planner again.
type planEvent struct {
	Day      int64          `json:"day"`
	Slots    int            `json:"slots"`
	Upgrades []upgradeEntry `json:"upgrades"`
}

type upgradeEntry struct {
	Deployment string `json:"deployment"`
	packageRef
	Version string `json:"version"`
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

	// Body is the answer, byte for byte. It follows the JSON line rather than being part of it.
	Body []byte `json:"-"`
}

func encodeRecord(r *record) ([]byte, error) {
	head, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(head)+1+len(r.Body))
	out = append(out, head...)
	out = append(out, '\n') // JSON escapes line breaks, so the first one ends the head
	return append(out, r.Body...), nil
}

// decodeRecord reads a record. Its Body shares memory with data.
func decodeRecord(data []byte) (*record, error) {
	head, body, ok := bytes.Cut(data, []byte("\n"))
	if !ok {
		return nil, errors.New("a record without an end of its head")
	}
	r := &record{Body: body}
	return r, json.Unmarshal(head, r)
}
