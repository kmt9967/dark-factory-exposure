package wire

import (
	"reflect"
	"strings"
	"testing"

	"exposure/internal/version"
)

const (
	goodRelease  = `{"package":"libz","version":"1.2.0","day":0}`
	goodAdvisory = `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":75,"likelihood":120,"day":3}`
	goodScan     = `{"day":4,"packages":[{"package":"libz","version":"1.0.0"}]}`
	goodChange   = `{"day":20,"criticality":5,"windows":[1,4]}`
	goodToken    = `{"team_id":"t1","token":"x","day":12}`
	goodPlan     = `{"day":7,"slots":12}`
)

func plain(t *testing.T, text string) version.V {
	t.Helper()
	v, err := version.Parse(version.Plain, text)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// with replaces old by new in a good body, and fails the test if old is not in it.
func with(t *testing.T, body, old, new string) string {
	t.Helper()
	if !strings.Contains(body, old) {
		t.Fatalf("%q is not in %s", old, body)
	}
	return strings.Replace(body, old, new, 1)
}

func TestDecodeAccepts(t *testing.T) {
	long := strings.Repeat("a", 64)
	cases := []struct {
		name string
		op   Op
		body string
	}{
		{"release", OpRelease, goodRelease},
		{"release with space around", OpRelease, "  \n" + goodRelease + "\t\n"},
		{"largest version", OpRelease, `{"package":"0-","version":"999999999.0.999999999","day":0}`},
		{"64 character name", OpRelease, `{"package":"` + long + `","version":"0.0.0","day":0}`},
		{"a very late day", OpRelease, `{"package":"a","version":"0.0.0","day":4000000000000000000}`},
		{"minus zero is the integer zero", OpRelease, `{"package":"a","version":"0.0.0","day":-0}`},
		{"advisory", OpAdvisory, goodAdvisory},
		{"open range", OpAdvisory, `{"advisory_id":"A.b:c_d-1","package":"libz","ranges":[{"introduced":null,"fixed":null}],"severity":0,"likelihood":0,"day":0}`},
		{"ten ranges", OpAdvisory, `{"advisory_id":"A","package":"p","ranges":[` + strings.TrimSuffix(strings.Repeat(`{"introduced":null,"fixed":"1.0.0"},`, 10), ",") + `],"severity":100,"likelihood":1000,"day":0}`},
		{"exploited", OpExploited, `{"day":9}`},
		{"scan", OpScan, goodScan},
		{"empty scan", OpScan, `{"day":4,"packages":[]}`},
		{"change", OpChange, goodChange},
		{"criticality only", OpChange, `{"day":1,"criticality":1}`},
		{"windows only", OpChange, `{"day":1,"windows":[6,0]}`},
		{"team token", OpToken, goodToken},
		{"feed token", OpToken, `{"role":"feed","token":"x","day":0}`},
		{"scanner token", OpToken, `{"role":"scanner","token":"x","day":0}`},
		{"plan", OpPlan, goodPlan},
		{"no slots", OpPlan, `{"day":0,"slots":0}`},
		{"most slots", OpPlan, `{"day":0,"slots":1000}`},
	}
	for _, c := range cases {
		if _, err := Decode(c.op, []byte(c.body)); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestDecodeRefuses(t *testing.T) {
	type bad struct {
		op   Op
		body string
	}
	cases := map[string]bad{}
	add := func(name string, op Op, body string) { cases[name] = bad{op, body} }

	for name, body := range map[string]string{
		"empty": "", "space": "  ", "array": "[]", "string": `"x"`, "number": "1", "null": "null",
		"true": "true", "cut off": `{"day":1`, "trailing value": goodPlan + "{}",
		"trailing text": goodPlan + "x", "trailing brace": goodPlan + "}",
		"two keys":    `{"day":1,"day":2,"slots":1}`,
		"not utf-8":   "{\"day\":1,\"slots\":1,\"\xff\":1}",
		"a BOM":       "\ufeff" + goodPlan,
		"deep":        strings.Repeat("[", 100000) + strings.Repeat("]", 100000),
		"capital key": `{"Day":7,"slots":12}`,
	} {
		add(name, OpPlan, body)
	}

	for _, day := range []string{"-1", "1.0", "1e2", `"1"`, "true", "null", "[1]", "9000000000000000001", "99999999999999999999"} {
		add("day "+day, OpPlan, with(t, goodPlan, `"day":7`, `"day":`+day))
	}
	for _, slots := range []string{"-1", "1001", "1.5", `"1"`, "null"} {
		add("slots "+slots, OpPlan, with(t, goodPlan, `"slots":12`, `"slots":`+slots))
	}
	add("no slots", OpPlan, `{"day":1}`)
	add("no day", OpPlan, `{"slots":1}`)
	add("extra field", OpPlan, with(t, goodPlan, `"day":7`, `"day":7,"x":1`))

	for _, v := range []string{`"1.2"`, `"1.2.0.0"`, `"01.2.0"`, `"1.2.0 "`, `"v1.2.0"`, `"1.-2.0"`, `"1000000000.0.0"`, `""`, "1", "null"} {
		add("version "+v, OpRelease, with(t, goodRelease, `"1.2.0"`, v))
	}
	for _, p := range []string{`""`, `"-a"`, `"A"`, `"a_b"`, `"a b"`, `"` + strings.Repeat("a", 65) + `"`, "null", "1"} {
		add("package "+p, OpRelease, with(t, goodRelease, `"libz"`, p))
	}

	for _, id := range []string{`""`, `"a/b"`, `"a b"`, `"é"`, `"` + strings.Repeat("a", 65) + `"`, "1"} {
		add("advisory_id "+id, OpAdvisory, with(t, goodAdvisory, `"A1"`, id))
	}
	add("severity 101", OpAdvisory, with(t, goodAdvisory, `"severity":75`, `"severity":101`))
	add("likelihood 1001", OpAdvisory, with(t, goodAdvisory, `"likelihood":120`, `"likelihood":1001`))
	ranges := `[{"introduced":"1.0.0","fixed":"1.2.0"}]`
	for name, list := range map[string]string{
		"none": `[]`, "null": `null`, "object": `{}`, "entry null": `[null]`,
		"eleven":        `[` + strings.TrimSuffix(strings.Repeat(`{"introduced":null,"fixed":null},`, 11), ",") + `]`,
		"no introduced": `[{"fixed":"1.2.0"}]`, "no fixed": `[{"introduced":"1.0.0"}]`,
		"unknown field": `[{"introduced":null,"fixed":null,"x":1}]`,
		"equal ends":    `[{"introduced":"1.0.0","fixed":"1.0.0"}]`,
		"reversed ends": `[{"introduced":"1.10.0","fixed":"1.9.0"}]`,
		"bad bound":     `[{"introduced":"1","fixed":null}]`,
		"bound is bool": `[{"introduced":false,"fixed":null}]`,
	} {
		add("ranges "+name, OpAdvisory, with(t, goodAdvisory, ranges, list))
	}

	add("scan without packages", OpScan, `{"day":1}`)
	add("scan packages null", OpScan, `{"day":1,"packages":null}`)
	add("package twice", OpScan, `{"day":1,"packages":[{"package":"a","version":"1.0.0"},{"package":"a","version":"1.0.1"}]}`)
	add("scan extra field inside", OpScan, with(t, goodScan, `"version":"1.0.0"`, `"version":"1.0.0","x":1`))

	add("nothing to change", OpChange, `{"day":1}`)
	add("criticality null", OpChange, `{"day":1,"criticality":null,"windows":[1]}`)
	add("windows null", OpChange, `{"day":1,"criticality":1,"windows":null}`)
	for _, c := range []string{"0", "6", "1.0"} {
		add("criticality "+c, OpChange, with(t, goodChange, `"criticality":5`, `"criticality":`+c))
	}
	for _, w := range []string{"[]", "[7]", "[-1]", "[1,1]", "[0,1,2,3,4,5,6,0]", `["1"]`, "[1.0]", "1"} {
		add("windows "+w, OpChange, with(t, goodChange, "[1,4]", w))
	}

	add("role and team", OpToken, `{"role":"feed","team_id":"t1","token":"x","day":0}`)
	add("neither role nor team", OpToken, `{"token":"x","day":0}`)
	add("role ops", OpToken, `{"role":"ops","token":"x","day":0}`)
	add("role null beside team", OpToken, `{"role":null,"team_id":"t1","token":"x","day":0}`)
	add("empty token", OpToken, with(t, goodToken, `"x"`, `""`))
	add("number token", OpToken, with(t, goodToken, `"x"`, `7`))
	add("bad team id", OpToken, with(t, goodToken, `"t1"`, `"t 1"`))

	for name, c := range cases {
		if got, err := Decode(c.op, []byte(c.body)); err == nil || got != nil {
			t.Errorf("%s: accepted as %#v", name, got)
		}
	}
}

func TestDecodedValues(t *testing.T) {
	got, err := Decode(OpAdvisory, []byte(goodAdvisory))
	if err != nil {
		t.Fatal(err)
	}
	from, to := plain(t, "1.0.0"), plain(t, "1.2.0")
	want := Advisory{ID: "A1", Ecosystem: version.Plain, Package: "libz", Ranges: []version.Range{{Introduced: &from, Fixed: &to}},
		Severity: 75, Likelihood: 120, Day: 3}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
}

const goodFleet = `{
 "teams":[{"team_id":"t1","token":"a"}],
 "deployments":[{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0,3]}],
 "feed_token":"f","scanner_token":"s","ops_token":"o"}`

func TestDecodeFleet(t *testing.T) {
	f, err := DecodeFleet([]byte(goodFleet))
	want := Fleet{Teams: []Team{{"t1", "a"}},
		Deployments: []Deployment{{ID: "d1", TeamID: "t1", Criticality: 3, Windows: []int{0, 3}}},
		FeedToken:   "f", ScannerToken: "s", OpsToken: "o"}
	if err != nil || !reflect.DeepEqual(f, want) {
		t.Fatalf("got %#v, %v", f, err)
	}
	for name, change := range map[string][2]string{
		"two callers, one token": {`"ops_token":"o"`, `"ops_token":"f"`},
		"team token is the feed": {`"token":"a"`, `"token":"f"`},
		"empty token":            {`"token":"a"`, `"token":""`},
		"unlisted team":          {`"team_id":"t1","criticality"`, `"team_id":"t2","criticality"`},
		"team twice":             {`{"team_id":"t1","token":"a"}`, `{"team_id":"t1","token":"a"},{"team_id":"t1","token":"b"}`},
		"deployment twice":       {`[0,3]}`, `[0,3]},{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0]}`},
		"criticality 0":          {`"criticality":3`, `"criticality":0`},
		"no windows":             {`[0,3]`, `[]`},
		"unknown field":          {`"ops_token":"o"`, `"ops_token":"o","x":1`},
		"unknown field inside":   {`"token":"a"`, `"token":"a","x":1`},
		"missing token":          {`,"ops_token":"o"`, ``},
		"teams not a list":       {`[{"team_id":"t1","token":"a"}]`, `{}`},
	} {
		if _, err := DecodeFleet([]byte(with(t, goodFleet, change[0], change[1]))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestExposureQuery(t *testing.T) {
	for raw, want := range map[string]ExposureQuery{
		"":                          {Limit: 100},
		"limit=1":                   {Limit: 1},
		"limit=500&other=1":         {Limit: 500},
		"after=d1%2FA1":             {Limit: 100, AfterDeployment: "d1", AfterAdvisory: "A1"},
		"after=d%3A1/A%2E1":         {Limit: 100, AfterDeployment: "d:1", AfterAdvisory: "A.1"},
		"deployment_id=d%3A1":       {Limit: 100, DeploymentID: "d:1"},
		"deployment_id=":            {Limit: 100, DeploymentID: "/"},
		"deployment_id=d1&limit=10": {Limit: 10, DeploymentID: "d1"},
	} {
		if got := ParseExposureQuery(raw); got != want {
			t.Errorf("%q: got %+v", raw, got)
		}
	}
	for _, raw := range []string{"limit=0", "limit=501", "limit=", "limit=-1", "limit=%2B5", "limit=1.0",
		"limit=x", "limit=1&limit=2", "after=", "after=d1", "after=d1/", "after=/A1", "after=a/b/c",
		"after=d+1/A1", "after=%zz"} {
		if got := ParseExposureQuery(raw); got.Problem == "" {
			t.Errorf("%q: accepted as %+v", raw, got)
		}
	}
	// The deployment is judged first, so it must survive a bad limit.
	if got := ParseExposureQuery("deployment_id=nope&limit=0"); got.DeploymentID != "nope" || got.Problem == "" {
		t.Errorf("got %+v", got)
	}
}
