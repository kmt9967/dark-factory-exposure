// Package api is the HTTP surface: it turns a request into a call on the core and writes
// the answer. It reads what came off the socket and decides nothing about the domain.
package api

import (
	"log"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"exposure/internal/dashboard"
	"exposure/internal/wire"
)

// Core is what the surface asks of the domain core; *core.Service implements it.
type Core interface {
	Execute(wire.Request) wire.Response
	// The two reads of the past take what was asked for, or why it was badly written.
	Deployment(token, id string, asOf *int64, problem string) wire.Response
	Advisory(token, id string) wire.Response
	Exposures(token string, q wire.ExposureQuery) wire.Response
	Summary(token string, at wire.Moment, problem string) wire.Response
	Reset(wire.Fleet) error
	Export() ([]byte, error)
	Import([]byte) error
}

// How long a request body may take to arrive. Without a limit a client that stops sending
// holds its connection, and whatever it had been given, for as long as it likes.
const (
	bodyTimeout   = 10 * time.Second
	importTimeout = 30 * time.Second
)

// Import bodies can be very large, so only so many are held in memory at once. More than
// one, so that a client that stalls does not make the others wait.
const importBuffers = 4

// Server routes requests to a Core.
type Server struct {
	core      Core
	buffering chan struct{} // held while an import body is in memory
	importing chan struct{} // one import at a time: unpacking one takes much memory

	bodyTimeout, importTimeout time.Duration // shortened by tests
}

// New returns the handler of the whole service.
func New(core Core) *Server {
	return &Server{
		core:          core,
		buffering:     make(chan struct{}, importBuffers),
		importing:     make(chan struct{}, 1),
		bodyTimeout:   bodyTimeout,
		importTimeout: importTimeout,
	}
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// One broken request must not take its connection down without an answer. Nothing is
	// written before the handler returns a response, so a 500 can still be sent.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic in %s %q: %v\n%s", r.Method, r.URL.Path, p, debug.Stack())
			write(w, wire.Error(http.StatusInternalServerError, wire.CodeInternal, "the request failed"))
		}
	}()
	// Also for a body no route reads: the server drains it before it answers. A request
	// without a body must be left alone, its connection is already being watched.
	if r.ContentLength != 0 {
		readWithin(w, s.bodyTimeout)
	}
	if servedDashboard(w, r) {
		return
	}
	write(w, s.route(w, r))
}

func write(w http.ResponseWriter, res wire.Response) {
	if res.Status == http.StatusNoContent {
		w.WriteHeader(res.Status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(res.Body)))
	w.WriteHeader(res.Status)
	// A failed write means the client has gone; there is nobody left to tell.
	_, _ = w.Write(res.Body)
}

// servedDashboard answers GET /dashboard and its files, the only answers that are not JSON.
// The page needs no token: it holds no data until its user gives one.
func servedDashboard(w http.ResponseWriter, r *http.Request) bool {
	path, ok := segments(r.URL)
	if r.Method != http.MethodGet || !ok || len(path) > 2 || path[0] != "dashboard" {
		return false
	}
	name := ""
	if len(path) == 2 {
		name = path[1]
	}
	return dashboard.Serve(w, name)
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) wire.Response {
	path, ok := segments(r.URL)
	if !ok {
		return notFound()
	}
	get, post := r.Method == http.MethodGet, r.Method == http.MethodPost
	switch {
	case len(path) == 1:
		switch {
		case get && path[0] == "health":
			return wire.JSON(http.StatusOK, map[string]string{"status": "ok"})
		case get && path[0] == "exposures":
			return s.core.Exposures(bearer(r), wire.ParseExposureQuery(r.URL.RawQuery))
		case get && path[0] == "summary":
			at, problem := wire.ParseMoment(r.URL.RawQuery)
			return s.core.Summary(bearer(r), at, problem)
		case post && path[0] == "releases":
			return s.execute(w, r, wire.OpRelease, path, "")
		case post && path[0] == "advisories":
			return s.execute(w, r, wire.OpAdvisory, path, "")
		case post && path[0] == "tokens":
			return s.execute(w, r, wire.OpToken, path, "")
		case post && path[0] == "plans":
			return s.execute(w, r, wire.OpPlan, path, "")
		case post && path[0] == "yanks":
			return s.execute(w, r, wire.OpYank, path, "")
		case post && path[0] == "freezes":
			return s.execute(w, r, wire.OpFreeze, path, "")
		case post && path[0] == "acceptances":
			return s.execute(w, r, wire.OpAccept, path, "")
		}
	case len(path) == 2:
		switch {
		case get && path[0] == "deployments":
			asOf, problem := wire.ParseAsOf(r.URL.RawQuery)
			return s.core.Deployment(bearer(r), path[1], asOf, problem)
		case get && path[0] == "advisories":
			return s.core.Advisory(bearer(r), path[1])
		case path[0] == "_test":
			switch {
			case post && path[1] == "reset":
				return s.reset(w, r)
			case get && path[1] == "export":
				return s.export()
			case post && path[1] == "import":
				return s.importState(w, r)
			}
		}
	case len(path) == 3 && post:
		switch {
		case path[0] == "advisories" && path[2] == "exploited":
			return s.execute(w, r, wire.OpExploited, path, path[1])
		case path[0] == "advisories" && path[2] == "amendments":
			return s.execute(w, r, wire.OpAmend, path, path[1])
		case path[0] == "advisories" && path[2] == "withdrawal":
			return s.execute(w, r, wire.OpWithdraw, path, path[1])
		case path[0] == "deployments" && path[2] == "scans":
			return s.execute(w, r, wire.OpScan, path, path[1])
		case path[0] == "deployments" && path[2] == "changes":
			return s.execute(w, r, wire.OpChange, path, path[1])
		}
	}
	return notFound()
}

// segments splits the path before decoding it, so an encoded slash stays inside its id.
// Empty segments match nothing.
func segments(u *url.URL) ([]string, bool) {
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/")
	if !ok {
		return nil, false
	}
	parts := strings.SplitN(rest, "/", 4)
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "" {
			return nil, false
		}
		parts[i] = decoded
	}
	return parts, true
}

func notFound() wire.Response {
	return wire.Error(http.StatusNotFound, wire.CodeNotFound, "there is no such route")
}

// bearer is the token of the Authorization header, or "" when there is none.
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimLeft(token, " ")
}
