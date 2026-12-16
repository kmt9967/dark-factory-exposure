// Package core is the service without its transport: what runs, what is exposed, who may ask,
// and what every request is answered, durably.
package core

import "exposure/internal/wire"

// Service answers every request of the API. All methods may be called at the same time.
type Service struct{}

// Open starts the service from the journal in dir, or empty when there is none.
func Open(dir string) (*Service, error) { return &Service{}, nil }

// Close releases the journal. No request may be running or follow.
func (s *Service) Close() error { return nil }

// Execute answers one of the seven POSTs.
func (s *Service) Execute(r wire.Request) wire.Response { return unfinished() }

// Deployment answers GET /deployments/{id}.
func (s *Service) Deployment(token, id string) wire.Response { return unfinished() }

// Advisory answers GET /advisories/{id}.
func (s *Service) Advisory(token, id string) wire.Response { return unfinished() }

// Exposures answers GET /exposures.
func (s *Service) Exposures(token string, q wire.ExposureQuery) wire.Response { return unfinished() }

// Summary answers GET /summary.
func (s *Service) Summary(token string) wire.Response { return unfinished() }

// Reset replaces all state with the fleet. An error means it could not be stored and nothing
// changed.
func (s *Service) Reset(f wire.Fleet) error { return nil }

// Export returns the document that Import restores the service from.
func (s *Service) Export() ([]byte, error) { return []byte("{}"), nil }

// Import replaces all state with that of an exported document. An error means nothing changed.
func (s *Service) Import(doc []byte) error { return nil }

func unfinished() wire.Response {
	return wire.Error(500, wire.CodeInternal, "not built yet")
}
