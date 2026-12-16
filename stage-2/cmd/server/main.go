// Command server runs the Exposure service. It reads PORT (default 8080) and DATA_DIR
// (default /data), and stops cleanly on SIGTERM or SIGINT.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"exposure/internal/api"
	"exposure/internal/core"
)

// How long a stop waits for requests in flight; Docker kills after ten seconds.
const drainTime = 5 * time.Second

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func env(name, otherwise string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return otherwise
}

func run() error {
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// The port is opened only after the journal is replayed, so /health cannot answer early.
	started := time.Now()
	service, err := core.Open(env("DATA_DIR", "/data"))
	if err != nil {
		return err
	}
	defer func() {
		if err := service.Close(); err != nil {
			log.Printf("closing the journal: %v", err)
		}
	}()

	listener, err := net.Listen("tcp", "0.0.0.0:"+env("PORT", "8080"))
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:                      api.New(service),
		ReadHeaderTimeout:            10 * time.Second,
		IdleTimeout:                  5 * time.Minute,
		DisableGeneralOptionsHandler: true, // so that OPTIONS * is a 404 like any unknown route
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	log.Printf("listening on %s, ready after %s", listener.Addr(), time.Since(started).Round(time.Millisecond))

	select {
	case err := <-served:
		return err
	case <-stop.Done():
	}
	log.Print("stopping")
	ctx, done := context.WithTimeout(context.Background(), drainTime)
	defer done()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("requests still in flight were cut off: %v", err)
		server.Close()
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
