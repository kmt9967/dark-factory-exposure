package wire

import (
	"testing"

	"exposure/internal/version"
)

func TestTheBodiesThatReviseAndAccept(t *testing.T) {
	good := map[Op][]string{
		OpAmend: {`{"day":0,"severity":0}`, `{"day":0,"ranges":[{"introduced":null,"fixed":"any text"}]}`,
			`{"day":0,"severity":100,"ranges":[{"introduced":"1","fixed":"2"}]}`},
		OpWithdraw:  {`{"day":0}`},
		OpAccept:    {`{"deployment_id":"d1","advisory_id":"A1","until":3,"day":3}`},
		OpExploited: {`{"day":3}`, `{"day":3,"since":0}`, `{"day":3,"since":3}`},
	}
	bad := map[Op][]string{
		OpAmend: {`{"day":0}`, `{"day":0,"severity":null}`, `{"day":0,"ranges":null}`, `{"day":0,"ranges":[]}`,
			`{"day":0,"severity":101}`, `{"severity":1}`, `{"day":0,"severity":1,"likelihood":1}`,
			`{"day":0,"ranges":[{"introduced":"1.0.0"}]}`, `{"day":0,"ranges":[{"introduced":1,"fixed":null}]}`,
			`{"day":0,"ranges":[{"introduced":null,"fixed":null,"other":1}]}`},
		OpWithdraw: {`{}`, `{"day":0,"severity":1}`},
		OpAccept: {`{"deployment_id":"d1","advisory_id":"A1","until":2,"day":3}`,
			`{"deployment_id":"d1","advisory_id":"A1","day":3}`,
			`{"deployment_id":"d/1","advisory_id":"A1","until":3,"day":3}`,
			`{"deployment_id":"d1","advisory_id":"A1","until":3,"day":3,"from":3}`},
		OpExploited: {`{"day":3,"since":4}`, `{"day":3,"since":-1}`, `{"day":3,"since":null}`},
	}
	for op, bodies := range good {
		for _, body := range bodies {
			if _, err := Decode(op, []byte(body)); err != nil {
				t.Errorf("%d %s: %v", op, body, err)
			}
		}
	}
	for op, bodies := range bad {
		for _, body := range bodies {
			if got, err := Decode(op, []byte(body)); err == nil {
				t.Errorf("%d %s: read as %+v", op, body, got)
			}
		}
	}
}

func TestParseRanges(t *testing.T) {
	text := func(s string) *string { return &s }
	got, err := ParseRanges(version.Plain, []RangeText{{nil, text("1.2.0")}, {text("2.0.0"), nil}})
	if err != nil || len(got) != 2 || got[0].Introduced != nil || got[0].Fixed.String() != "1.2.0" || got[1].Fixed != nil {
		t.Errorf("two ranges: %+v, %v", got, err)
	}
	if got, err := ParseRanges(version.Plain, nil); got != nil || err != nil {
		t.Errorf("no ranges: %+v, %v", got, err)
	}
	for _, r := range []RangeText{{text("1.0"), nil}, {nil, text("x")}, {text("2.0.0"), text("2.0.0")}} {
		if got, err := ParseRanges(version.Plain, []RangeText{r}); err == nil {
			t.Errorf("a bad range was read as %+v", got)
		}
	}
	// The same text may be a version of one ecosystem and not of another.
	if _, err := ParseRanges(version.Heron, []RangeText{{text("1.0"), nil}}); err != nil {
		t.Errorf("heron 1.0: %v", err)
	}
}

func TestParseMoment(t *testing.T) {
	for query, want := range map[string][2]int64{
		"": {-1, -1}, "as_of=0": {0, -1}, "as_of=3&known=3": {3, 3}, "known=9&as_of=3&other=x": {3, 9},
	} {
		m, problem := ParseMoment(query)
		got := [2]int64{-1, -1}
		if m.AsOf != nil {
			got[0] = *m.AsOf
		}
		if m.Known != nil {
			got[1] = *m.Known
		}
		if problem != "" || got != want {
			t.Errorf("%q: %v %q, want %v", query, got, problem, want)
		}
		if q := ParseExposureQuery(query); q.Problem != "" || (q.Known == nil) != (want[1] < 0) {
			t.Errorf("%q for exposures: %+v", query, q)
		}
	}
	for _, query := range []string{
		"known=3", "as_of=3&known=2", "as_of=3&known=", "as_of=3&known=x", "as_of=3&known=4&known=4",
		"as_of=x&known=4", "as_of=",
	} {
		if m, problem := ParseMoment(query); problem == "" || m.AsOf != nil || m.Known != nil {
			t.Errorf("%q: %+v %q", query, m, problem)
		}
		if q := ParseExposureQuery(query); q.Problem == "" {
			t.Errorf("%q for exposures: no problem", query)
		}
	}
}
