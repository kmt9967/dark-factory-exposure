package core

import (
	"bytes"
	"encoding/json"
	"errors"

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

type releaseEvent struct {
	Package string    `json:"package"`
	Version version.V `json:"version"`
	Day     int64     `json:"day"`
}

type advisoryEvent struct {
	ID         string          `json:"id"`
	Package    string          `json:"package"`
	Ranges     []version.Range `json:"ranges"`
	Severity   int             `json:"severity"`
	Likelihood int             `json:"likelihood"`
	Day        int64           `json:"day"`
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
	Deployment string    `json:"deployment"`
	Package    string    `json:"package"`
	Version    version.V `json:"version"`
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
