package wire

import (
	"strings"
	"testing"

	"exposure/internal/version"
)

func TestRequires(t *testing.T) {
	release := func(requires string) (Release, string) {
		req := NewRequest(Received{Op: OpRelease, Path: "/releases", Keys: []string{"k"},
			Body: []byte(`{"ecosystem":"wren","package":"app","version":"2.1.0","day":3` + requires + `}`)})
		if req.Problem != "" {
			return Release{}, req.Problem
		}
		return req.Body.(Release), ""
	}
	if r, problem := release(""); problem != "" || len(r.Requires) != 0 {
		t.Errorf("without requires: %v %q", r.Requires, problem)
	}
	r, problem := release(`,"requires":[{"package":"libz","range":{"introduced":"1.2.0","fixed":null}}]`)
	if problem != "" || len(r.Requires) != 1 || r.Requires[0].Package != "libz" ||
		r.Requires[0].Range.Introduced.String() != "1.2.0" || r.Requires[0].Range.Fixed != nil {
		t.Errorf("got %+v %q", r.Requires, problem)
	}
	entry := func(name, bounds string) string { return `{"package":"` + name + `","range":` + bounds + `}` }
	open := `{"introduced":null,"fixed":null}`
	var eleven []string
	for _, c := range "abcdefghijk" {
		eleven = append(eleven, entry(string(c), open))
	}
	if _, problem := release(`,"requires":[` + strings.Join(eleven[:10], ",") + `]`); problem != "" {
		t.Errorf("ten requirements: %q", problem)
	}
	for name, bad := range map[string]string{
		"null":            `null`,
		"eleven":          `[` + strings.Join(eleven, ",") + `]`,
		"own package":     `[` + entry("app", open) + `]`,
		"named twice":     `[` + entry("libz", open) + `,` + entry("libz", open) + `]`,
		"another field":   `[{"package":"libz","range":` + open + `,"ecosystem":"wren"}]`,
		"no range":        `[{"package":"libz"}]`,
		"one bound":       `[` + entry("libz", `{"introduced":null}`) + `]`,
		"empty range":     `[` + entry("libz", `{"introduced":"1.0.0","fixed":"1.0.0"}`) + `]`,
		"wrong ecosystem": `[` + entry("libz", `{"introduced":"1.0","fixed":null}`) + `]`,
		"not a list":      `{}`,
	} {
		if _, problem := release(`,"requires":` + bad); problem == "" {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestRequirementsRender(t *testing.T) {
	v, err := version.Parse(version.Heron, "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	got := string(JSON(200, ReleaseBody{ReleaseView{Requires: Requirements([]Requirement{{"libz", version.Range{Fixed: &v}}})}}).Body)
	if want := `"requires":[{"package":"libz","range":{"introduced":null,"fixed":"2.0.0"}}]`; !strings.Contains(got, want) {
		t.Errorf("got %s", got)
	}
	if got := string(JSON(200, ReleaseBody{}).Body); !strings.Contains(got, `"requires":[]`) {
		t.Errorf("got %s", got)
	}
}

func TestAsOf(t *testing.T) {
	for raw, want := range map[string]int64{"as_of=0": 0, "as_of=12": 12, "x=1&as_of=007": 7} {
		day, problem := ParseAsOf(raw)
		if problem != "" || day == nil || *day != want {
			t.Errorf("%q: %v %q", raw, day, problem)
		}
		if q := ParseExposureQuery(raw); q.Problem != "" || q.AsOf == nil || *q.AsOf != want {
			t.Errorf("%q in the exposure query: %+v", raw, q)
		}
	}
	for _, raw := range []string{"", "limit=2"} {
		if day, problem := ParseAsOf(raw); day != nil || problem != "" {
			t.Errorf("%q: %v %q", raw, day, problem)
		}
	}
	for _, raw := range []string{"as_of=", "as_of=-1", "as_of=%2B1", "as_of=1.0", "as_of=x", "as_of=1&as_of=1",
		"as_of=9000000000000000001", "as_of=99999999999999999999", "as_of=%zz"} {
		if day, problem := ParseAsOf(raw); day != nil || problem == "" {
			t.Errorf("%q: %v %q", raw, day, problem)
		}
		if q := ParseExposureQuery(raw); q.Problem == "" || q.AsOf != nil {
			t.Errorf("%q in the exposure query: %+v", raw, q)
		}
	}
}
