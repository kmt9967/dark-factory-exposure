package api

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"exposure/internal/wire"
)

// quiet is a Core that may be called from many requests at once.
type quiet struct{ Core }

func (quiet) Execute(wire.Request) wire.Response { return wire.JSON(200, struct{}{}) }
func (quiet) Import([]byte) error                { return nil }

// stall sends the headers of a POST and only the first byte of its body.
func stall(t *testing.T, server *httptest.Server, path string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n{", path)
	time.Sleep(50 * time.Millisecond) // let it reach the handler
	return conn
}

func importWithin(t *testing.T, server *httptest.Server, d time.Duration) {
	t.Helper()
	client := http.Client{Timeout: d}
	res, err := client.Post(server.URL+"/_test/import", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Errorf("import: %d", res.StatusCode)
	}
}

func TestStalledImportDoesNotHoldUpTheNext(t *testing.T) {
	server := httptest.NewServer(New(quiet{}))
	defer server.Close()
	defer server.CloseClientConnections()
	stall(t, server, "/_test/import")
	importWithin(t, server, 2*time.Second)
}

// Every buffer stalled: the next import waits only until a deadline frees one.
func TestStalledBodiesAreGivenUp(t *testing.T) {
	api := New(quiet{})
	api.bodyTimeout, api.importTimeout = 300*time.Millisecond, 600*time.Millisecond
	server := httptest.NewServer(api)
	defer server.Close()
	defer server.CloseClientConnections()

	var conns []net.Conn
	for range importBuffers {
		conns = append(conns, stall(t, server, "/_test/import"))
	}
	// A route that reads its body, and one that does not.
	conns = append(conns, stall(t, server, "/plans"), stall(t, server, "/nothing"))
	importWithin(t, server, 3*time.Second)

	for i, conn := range conns {
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		// Ends without a timeout only if the server answered and closed.
		if answer, err := io.ReadAll(conn); err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 ") {
			t.Errorf("stalled request %d: %q, %v", i, answer, err)
		}
	}
}

// A deadline for the body must not outlive it: the same connection serves a slow request
// and the ones after it.
func TestDeadlineEndsWithTheBody(t *testing.T) {
	api := New(quiet{})
	api.bodyTimeout = 200 * time.Millisecond
	server := httptest.NewServer(api)
	defer server.Close()
	for range 3 {
		res, err := server.Client().Post(server.URL+"/plans", "application/json", strings.NewReader(`{"day":0,"slots":1}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		time.Sleep(300 * time.Millisecond)
		if res.StatusCode != 200 {
			t.Errorf("got %d", res.StatusCode)
		}
	}
}
