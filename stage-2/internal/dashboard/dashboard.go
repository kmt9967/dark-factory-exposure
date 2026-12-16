// Package dashboard is the operations page: a few files embedded in the binary. The page reads
// the fleet through the public API with the token its user types, so the server adds nothing
// to it and needs no session.
package dashboard

import (
	"embed"
	"net/http"
	"strconv"
)

//go:embed assets
var files embed.FS

// The files of the page, by the path segment after /dashboard.
var assets = map[string]struct{ file, contentType string }{
	"":              {"assets/index.html", "text/html; charset=utf-8"},
	"dashboard.css": {"assets/dashboard.css", "text/css; charset=utf-8"},
	"dashboard.js":  {"assets/dashboard.js", "text/javascript; charset=utf-8"},
	"icon.svg":      {"assets/icon.svg", "image/svg+xml"},
}

// The browser is told that nothing may come from, or go to, any other host, and that no
// inline script or style runs. A token typed into the page cannot leave it.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Serve writes the file of that name and reports whether there is one.
func Serve(w http.ResponseWriter, name string) bool {
	asset, ok := assets[name]
	if !ok {
		return false
	}
	body, err := files.ReadFile(asset.file)
	if err != nil { // a file of the table is missing from the build
		return false
	}
	h := w.Header()
	h.Set("Content-Type", asset.contentType)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	// The files change only with the binary, and an old script beside a new page breaks it.
	h.Set("Cache-Control", "no-cache")
	_, _ = w.Write(body) // a failed write means the browser has gone
	return true
}
