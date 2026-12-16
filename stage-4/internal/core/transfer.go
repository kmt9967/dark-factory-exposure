package core

import (
	"fmt"
	"log"

	"exposure/internal/core/journal"
	"exposure/internal/wire"
)

// Reset, export and import: the operations on the whole state.

// Reset replaces all state with the fleet. An error means it could not be stored and nothing
// changed.
func (s *Service) Reset(f wire.Fleet) error {
	r := &record{Event: &event{Reset: resetOf(f)}}
	fresh := newState()
	if err := fresh.apply(r, journal.Place{}); err != nil {
		return err
	}
	data, err := encodeHead(r) // all of it: a reset has no answer
	if err != nil {
		return err
	}
	return s.replace(fresh, journal.BlocksOf(data))
}

func resetOf(f wire.Fleet) *resetEvent {
	grant := func(who caller, token string) tokenGrant {
		hash := hashToken(token)
		return tokenGrant{Caller: who, Hash: hash[:]}
	}
	e := &resetEvent{
		Past: true, Late: true,
		Tokens: []tokenGrant{
			grant(feed, f.FeedToken), grant(scanner, f.ScannerToken), grant(ops, f.OpsToken),
		},
		Deployments: make([]deploymentEntry, len(f.Deployments)),
	}
	for _, t := range f.Teams {
		e.Tokens = append(e.Tokens, grant(teamCaller(t.ID), t.Token))
	}
	for i, d := range f.Deployments {
		e.Deployments[i] = deploymentEntry{
			ID: d.ID, Team: d.TeamID, Criticality: d.Criticality, Windows: d.Windows,
		}
	}
	return e
}

// Import replaces all state with that of an exported document. An error means nothing changed;
// it is ErrDocument when the document is at fault.
func (s *Service) Import(doc []byte) error {
	blocks, err := journal.DecodeDocument(doc)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDocument, err)
	}
	fresh := newState()
	if err := journal.Replay(blocks, decodeRecord, fresh.apply); err != nil {
		return fmt.Errorf("%w: %w", ErrDocument, err)
	}
	for r := fresh.takeOver(); r != nil; r = fresh.takeOver() {
		head, err := encodeHead(r)
		if err != nil {
			return err
		}
		if err := fresh.apply(r, journal.Place{}); err != nil {
			return err
		}
		blocks = append(blocks, journal.BlocksOf(head)...)
	}
	return s.replace(fresh, blocks)
}

// takeOver returns the next record that has to follow what an earlier stage of the service
// stored, or nil. Stages 1 and 2 could not be asked about days before the highest one they had
// accepted, and stages 1 to 3 took no scans of such days.
func (s *state) takeOver() *record {
	switch {
	case len(s.current) == 0: // before the first reset
		return nil
	case !s.pastKnown:
		return &record{Event: &event{Floor: &floorEvent{Day: s.day}}}
	case !s.scansKnown:
		return &record{Event: &event{Mark: &markEvent{Day: s.day}}}
	default:
		return nil
	}
}

// replace puts a complete state and the journal that leads to it in the place of the present
// ones, on disk first.
func (s *Service) replace(fresh *state, blocks []journal.Block) error {
	s.deciding.Lock()
	defer s.deciding.Unlock()
	next, err := journal.Create(s.dir, blocks)
	if err != nil {
		return err
	}
	s.visible.Lock()
	s.state = fresh
	s.visible.Unlock()
	if err := s.journal.Close(); err != nil {
		log.Printf("closing the replaced journal: %v", err)
	}
	s.journal = next
	s.changes++
	return nil
}

// Export returns the document that Import restores the service from. The caller must not change
// it: requests that find nothing new in between share one.
func (s *Service) Export() ([]byte, error) {
	s.exporting.Lock()
	defer s.exporting.Unlock()

	s.deciding.Lock()
	at := s.changes
	if s.exported != nil && s.exportedAt == at {
		s.deciding.Unlock()
		return s.exported, nil
	}
	blocks := s.journal.Blocks()
	s.deciding.Unlock()

	s.exported = nil // lets the old document go before the new one is built
	s.exported, s.exportedAt = journal.EncodeDocument(blocks()), at
	return s.exported, nil
}
