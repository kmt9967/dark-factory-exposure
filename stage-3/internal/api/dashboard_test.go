package api

import (
	"regexp"
	"strings"
	"testing"
)

func TestDashboardIsServedFromTheBinary(t *testing.T) {
	core := &recorder{}
	page := send(core, "GET", "/dashboard", "")
	if page.Code != 200 || page.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("got %d %q", page.Code, page.Header().Get("Content-Type"))
	}
	if policy := page.Header().Get("Content-Security-Policy"); !strings.HasPrefix(policy, "default-src 'none';") ||
		strings.Contains(policy, "unsafe") {
		t.Errorf("policy %q", policy)
	}

	// Every file the page names is served here, and nothing comes from elsewhere.
	html := page.Body.String()
	weight := len(html)
	for _, ref := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		if !strings.HasPrefix(ref[1], "/dashboard/") {
			t.Errorf("the page loads %q", ref[1])
			continue
		}
		file := send(core, "GET", ref[1], "")
		if file.Code != 200 || file.Body.Len() == 0 || strings.HasPrefix(file.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s: %d %q", ref[1], file.Code, file.Header().Get("Content-Type"))
		}
		weight += file.Body.Len()
	}
	if weight > 100_000 {
		t.Errorf("the page weighs %d bytes", weight)
	}
	if core.call != "" {
		t.Errorf("the page reads the core: %s", core.call)
	}
}

// What the specification names, the page has before any script runs.
func TestDashboardNamesItsControls(t *testing.T) {
	html := send(&recorder{}, "GET", "/dashboard", "").Body.String()
	for _, id := range []string{"dashboard-token", "dashboard-open", "dashboard-refresh", "dashboard-error",
		"summary-day", "summary-open-exposures", "summary-overdue", "summary-exploited-open", "summary-risk",
		"exposures-ecosystem", "exposures"} {
		if n := strings.Count(html, `data-testid="`+id+`"`); n != 1 {
			t.Errorf("%s appears %d times", id, n)
		}
	}
	values := regexp.MustCompile(`<option value="([^"]*)"`).FindAllStringSubmatch(html, -1)
	got := []string{}
	for _, v := range values {
		got = append(got, v[1])
	}
	if strings.Join(got, ",") != ",plain,wren,heron,crane" {
		t.Errorf("options %q", got)
	}
}

func TestDashboardUnknownFiles(t *testing.T) {
	for _, path := range []string{"/dashboard/", "/dashboard/nothing", "/dashboard/dashboard.go",
		"/dashboard/..", "/dashboard/assets/index.html", "/dashboard/%2e%2e%2fdashboard.go"} {
		refused(t, send(&recorder{}, "GET", path, ""), 404, "not_found")
	}
	refused(t, send(&recorder{}, "POST", "/dashboard", ""), 404, "not_found")
}
