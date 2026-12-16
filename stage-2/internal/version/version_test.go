package version

import (
	"encoding/json"
	"testing"
)

func must(t *testing.T, s string) V {
	t.Helper()
	v, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return v
}

func TestParseAcceptsTheTextForm(t *testing.T) {
	for _, s := range []string{"0.0.0", "1.2.3", "10.0.10", "999999999.999999999.999999999"} {
		if got := must(t, s).String(); got != s {
			t.Errorf("Parse(%q).String() = %q", s, got)
		}
	}
}

func TestParseRefusesAnythingElse(t *testing.T) {
	for _, s := range []string{
		"", ".", "..", "1", "1.2", "1.2.", ".1.2", "1..2", "1.2.3.4", "1.2.3.",
		"01.2.3", "1.02.3", "1.2.03", "00.0.0", "1000000000.0.0", "0.0.1000000000",
		"v1.2.3", "1.2.3-rc1", "1.2.3+b", " 1.2.3", "1.2.3 ", "1.2.3\n", "-1.2.3", "+1.2.3",
		"1.2.x", "1,2,3", "1e1.0.0", "0x1.0.0", "1_0.0.0", "١.٢.٣", "1.2.3\x00",
	} {
		if v, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %v, want an error", s, v)
		}
	}
}

func TestCompareIsNumericByComponent(t *testing.T) {
	ascending := []string{"0.0.0", "0.0.1", "0.0.10", "0.1.0", "1.0.0", "1.9.0", "1.9.11",
		"1.10.0", "2.0.0", "10.0.0", "999999999.0.0"}
	for i, a := range ascending {
		for j, b := range ascending {
			if got := must(t, a).Compare(must(t, b)); got != order(uint32(i), uint32(j)) {
				t.Errorf("%s compared with %s = %d", a, b, got)
			}
		}
	}
}

func TestRangeIncludesIntroducedAndExcludesFixed(t *testing.T) {
	low, high := must(t, "1.0.0"), must(t, "1.2.0")
	for _, c := range []struct {
		r    Range
		v    string
		want bool
	}{
		{Range{&low, &high}, "0.9.9", false},
		{Range{&low, &high}, "1.0.0", true},
		{Range{&low, &high}, "1.1.999", true},
		{Range{&low, &high}, "1.2.0", false},
		{Range{nil, &high}, "0.0.0", true},
		{Range{nil, &high}, "1.2.0", false},
		{Range{&low, nil}, "999999999.0.0", true},
		{Range{&low, nil}, "0.9.0", false},
		{Range{nil, nil}, "0.0.0", true},
	} {
		if got := c.r.Contains(must(t, c.v)); got != c.want {
			t.Errorf("%v contains %s = %v, want %v", c.r, c.v, got, c.want)
		}
	}
}

func TestRangeIsStoredAsTextAndNull(t *testing.T) {
	low := must(t, "1.10.0")
	stored, err := json.Marshal(Range{Introduced: &low})
	if err != nil || string(stored) != `{"introduced":"1.10.0","fixed":null}` {
		t.Fatalf("stored as %s, %v", stored, err)
	}
	var back Range
	if err := json.Unmarshal(stored, &back); err != nil || back.Fixed != nil || *back.Introduced != low {
		t.Errorf("read back %v, %v", back, err)
	}
	if err := json.Unmarshal([]byte(`{"introduced":"1.010.0","fixed":null}`), &back); err == nil {
		t.Error("a version with a leading zero was read back")
	}
}
