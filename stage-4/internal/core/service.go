// Package core is the service without its transport: what runs, what is exposed, who may ask,
// and what every request is answered, durably.
//
// A request is decided on the state as it is (decide.go), the decision is written to the
// journal, and then it is applied to the state (apply.go). A restart and an import apply the
// journal's records again and decide nothing.
package core

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"exposure/internal/core/journal"
	"exposure/internal/planner"
	"exposure/internal/rules"
	"exposure/internal/wire"
)

// ErrDocument reports that an import was given something this service did not export.
var ErrDocument = errors.New("not a document exported by this service")

// longWait is how long a plan request may have queued before it takes the planner's cheap path
// even when nobody waits behind it.
const longWait = 100 * time.Millisecond

// Service answers every request of the API. All methods may be called at the same time.
type Service struct {
	dir  string
	plan propose

	// deciding is held from the first check of a change until it is applied, so changes happen
	// one after the other. Whoever holds it may read the state without visible.
	deciding sync.Mutex
	journal  *journal.Journal
	changes  uint64 // counts records, to tell whether an export is still current

	// visible guards the state against readers during the short moment a change is applied. It
	// is taken after the journal has the change: nobody ever reads what a crash could undo.
	visible sync.RWMutex
	state   *state

	plansWaiting atomic.Int32

	exporting  sync.Mutex
	exported   []byte // the latest export, shared between requests while it is current
	exportedAt uint64 // s.changes at that time
}

// Open starts the service from the journal in dir, or empty when there is none.
func Open(dir string) (*Service, error) {
	s := &Service{dir: dir, plan: planner.Plan, state: newState()}
	var err error
	s.journal, err = journal.Open(dir, decodeRecord, s.state.apply)
	if err != nil {
		return nil, err
	}
	for r := s.state.takeOver(); r != nil; r = s.state.takeOver() {
		if err := s.commit(r); err != nil {
			s.journal.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close releases the journal. No request may be running or follow.
func (s *Service) Close() error { return s.journal.Close() }

// Execute answers one of the POSTs that change state. When it returns, the answer is durable.
func (s *Service) Execute(r wire.Request) wire.Response {
	answer, readBody := s.answer(&r)
	if readBody == nil {
		return answer
	}
	body, err := readBody()
	if err != nil { // only damaged memory can get here: the block was read or written before
		log.Printf("reading an answer: %v", err)
		return refuse(500, wire.CodeInternal, "the first answer cannot be read").response()
	}
	answer.Body = body
	return answer
}

// answer decides a request and commits the decision. For a repeated request and for a plan it
// returns how to get the body of the answer, which may take a moment and needs no lock.
func (s *Service) answer(r *wire.Request) (answer wire.Response, readBody func() ([]byte, error)) {
	plan := s.plan
	if r.Op == wire.OpPlan {
		s.plansWaiting.Add(1)
		arrived := time.Now()
		s.deciding.Lock()
		othersWait := s.plansWaiting.Add(-1) > 0
		quick := othersWait || time.Since(arrived) > longWait
		plan = func(in *rules.Input) []rules.Upgrade {
			in.Quick = quick
			return s.plan(in)
		}
	} else {
		s.deciding.Lock()
	}
	defer s.deciding.Unlock()

	ruling := s.state.decide(r, plan)
	if ruling.repeats != nil {
		return ruling.answer, ruling.repeats.read(s.journal)
	}
	if !ruling.remember {
		return ruling.answer, nil
	}
	first := &record{
		Caller: ruling.caller, Key: r.Key, Fingerprint: r.Fingerprint[:],
		Status: ruling.answer.Status, Event: ruling.change, Body: ruling.answer.Body,
	}
	if ruling.change != nil && ruling.change.Plan != nil {
		body := ruling.change.Plan.answer
		first.Body, first.Pieces = body.pack(), true
		readBody = func() ([]byte, error) { return body.join(), nil }
	}
	if err := s.commit(first); err != nil {
		log.Printf("storing an answer: %v", err)
		return storageFailed().response(), nil
	}
	return ruling.answer, readBody
}

// commit stores a record and then applies it. An error means that neither happened. The caller
// holds s.deciding.
func (s *Service) commit(r *record) error {
	head, err := encodeHead(r)
	if err != nil {
		return err
	}
	at, err := s.journal.Append(head, r.Body)
	if err != nil {
		return err
	}
	s.changes++
	s.visible.Lock()
	defer s.visible.Unlock()
	if err := s.state.apply(r, at); err != nil {
		// decide accepts only what apply can do. If they disagree the state can no longer be
		// trusted to follow the journal, and going on would only spread that.
		panic(fmt.Sprintf("a decided change cannot be applied: %v", err))
	}
	return nil
}

// Deployment answers GET /deployments/{id}. For the state at the end of an earlier day, asOf is
// that day; problem is what is wrong with how it was written.
func (s *Service) Deployment(token, id string, asOf *int64, problem string) wire.Response {
	return read(s, func(st *state) (wire.DeploymentBody, *refusal) {
		return st.showDeployment(token, id, asOf, problem)
	})
}

// Advisory answers GET /advisories/{id}.
func (s *Service) Advisory(token, id string) wire.Response {
	return read(s, func(st *state) (wire.AdvisoryBody, *refusal) {
		return st.showAdvisory(token, id)
	})
}

// Exposures answers GET /exposures.
func (s *Service) Exposures(token string, q wire.ExposureQuery) wire.Response {
	return read(s, func(st *state) (wire.ExposuresBody, *refusal) {
		return st.listExposures(token, q)
	})
}

// Summary answers GET /summary; problem is what is wrong with how at was written.
func (s *Service) Summary(token string, at wire.Moment, problem string) wire.Response {
	return read(s, func(st *state) (wire.SummaryView, *refusal) {
		return st.summarize(token, at, problem)
	})
}

// read runs a query on the state. The view must hold no reference to anything that changes,
// because it is rendered after other requests may go on.
func read[View any](s *Service, query func(*state) (View, *refusal)) wire.Response {
	s.visible.RLock()
	view, no := query(s.state)
	s.visible.RUnlock()
	if no != nil {
		return no.response()
	}
	return wire.JSON(200, view)
}
