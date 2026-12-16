package api

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"exposure/internal/core"
	"exposure/internal/wire"
)

// The most bytes read of each kind of body. The largest honest request is a few kilobytes,
// a reset some tens of them, and an import the whole history of a quarter.
const (
	maxRequestBody = 4 << 20
	maxResetBody   = 32 << 20
	maxImportBody  = 256 << 20
)

// The most set aside on the word of Content-Length, before any of the body has arrived.
const maxPrealloc = 32 << 20

// readWithin ends the reading of the request body after d. The server lifts the deadline
// itself once the whole body is in.
func readWithin(w http.ResponseWriter, d time.Duration) {
	// Only a writer with no connection behind it, as in tests, cannot set one.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
}

var errTooLarge = errors.New("the request body is too large")

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	var b bytes.Buffer
	if n := min(r.ContentLength, limit, maxPrealloc); n > 0 {
		b.Grow(int(n) + bytes.MinRead) // spares the copies of a large import
	}
	_, err := b.ReadFrom(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return nil, errTooLarge
	case err != nil && !errors.Is(err, io.EOF):
		return nil, errors.New("the request body could not be read")
	}
	return b.Bytes(), nil
}

// execute hands a POST that changes state to the core. A bad body or key is not answered here:
// the core refuses a bad token or an unknown id first.
func (s *Server) execute(w http.ResponseWriter, r *http.Request, op wire.Op, path []string, id string) wire.Response {
	body, err := readBody(w, r, maxRequestBody)
	req := wire.NewRequest(wire.Received{
		Op:     op,
		Token:  bearer(r),
		Path:   "/" + strings.Join(path, "/"),
		PathID: id,
		Keys:   r.Header.Values("Idempotency-Key"),
		Body:   body,
	})
	if err != nil {
		req.Body, req.Problem = nil, err.Error()
	}
	return s.core.Execute(req)
}

func invalid(err error) wire.Response {
	return wire.Error(http.StatusUnprocessableEntity, wire.CodeValidationFailed, err.Error())
}

func failed(what string, err error) wire.Response {
	log.Printf("%s: %v", what, err)
	return wire.Error(http.StatusInternalServerError, wire.CodeInternal, what+" failed")
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) wire.Response {
	body, err := readBody(w, r, maxResetBody)
	if err != nil {
		return invalid(err)
	}
	fleet, err := wire.DecodeFleet(body)
	if err != nil {
		return invalid(err)
	}
	if err := s.core.Reset(fleet); err != nil {
		return failed("the reset", err)
	}
	return wire.Response{Status: http.StatusNoContent}
}

func (s *Server) export() wire.Response {
	document, err := s.core.Export()
	if err != nil {
		return failed("the export", err)
	}
	return wire.Response{Status: http.StatusOK, Body: document}
}

// acquire waits for a place in slots; false when the request was abandoned first.
func acquire(r *http.Request, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-r.Context().Done():
		return false
	}
}

func abandoned() wire.Response {
	return wire.Error(http.StatusServiceUnavailable, wire.CodeUnavailable, "the request was abandoned")
}

func (s *Server) importState(w http.ResponseWriter, r *http.Request) wire.Response {
	if !acquire(r, s.buffering) {
		return abandoned()
	}
	defer func() { <-s.buffering }()
	readWithin(w, s.importTimeout) // from here, not from when the wait began
	body, err := readBody(w, r, maxImportBody)
	if err != nil {
		return invalid(err)
	}
	// Taken only now that the body is here: nothing a client does can hold this one.
	if !acquire(r, s.importing) {
		return abandoned()
	}
	defer func() { <-s.importing }()
	switch err := s.core.Import(body); {
	case errors.Is(err, core.ErrDocument):
		return invalid(err)
	case err != nil:
		return failed("the import", err) // storage, not the caller's fault
	}
	return wire.Response{Status: http.StatusNoContent}
}
