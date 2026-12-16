package wire

import (
	"crypto/sha256"
	"strings"
	"testing"

	"exposure/internal/version"
)

func TestEcosystemIsOptionalAndPlainWithoutIt(t *testing.T) {
	for body, want := range map[string]version.Ecosystem{
		goodRelease: version.Plain,
		`{"ecosystem":"plain","package":"libz","version":"1.2.0","day":0}`:       version.Plain,
		`{"ecosystem":"wren","package":"libz","version":"1.2.0-rc.1","day":0}`:   version.Wren,
		`{"ecosystem":"heron","package":"libz","version":"1!2.0.post3","day":0}`: version.Heron,
		`{"ecosystem":"crane","package":"libz","version":"2:0.9~rc1-1","day":0}`: version.Crane,
	} {
		got, err := Decode(OpRelease, []byte(body))
		if err != nil || got.(Release).Ecosystem != want {
			t.Errorf("%s: %+v, %v", body, got, err)
		}
	}
}

func TestEcosystemRefusals(t *testing.T) {
	for name, value := range map[string]string{
		"null": "null", "unknown": `"pip"`, "empty": `""`, "capital": `"Wren"`, "number": "1",
	} {
		body := `{"ecosystem":` + value + `,"package":"libz","version":"1.0.0","day":0}`
		if _, err := Decode(OpRelease, []byte(body)); err == nil {
			t.Errorf("ecosystem %s: accepted", name)
		}
	}
	// The text is judged in the package's ecosystem.
	for eco, text := range map[string]string{
		"plain": "1.0.0-rc.1", "wren": "1.0", "heron": "1.0-1", "crane": "a1",
	} {
		body := `{"ecosystem":"` + eco + `","package":"libz","version":"` + text + `","day":0}`
		if _, err := Decode(OpRelease, []byte(body)); err == nil {
			t.Errorf("%s version %q: accepted", eco, text)
		}
	}
	long := `{"ecosystem":"crane","package":"libz","version":"1.` + strings.Repeat("a", 63) + `","day":0}`
	if _, err := Decode(OpRelease, []byte(long)); err == nil {
		t.Error("a version of 65 characters was accepted")
	}
}

func TestRangesAreOrderedInTheAdvisorysEcosystem(t *testing.T) {
	advisory := func(eco, from, to string) error {
		_, err := Decode(OpAdvisory, []byte(`{"advisory_id":"A","ecosystem":"`+eco+`","package":"p","ranges":[{"introduced":"`+
			from+`","fixed":"`+to+`"}],"severity":1,"likelihood":1,"day":0}`))
		return err
	}
	if err := advisory("wren", "1.0.0-rc.1", "1.0.0"); err != nil {
		t.Errorf("a pre-release is older than its release: %v", err)
	}
	if err := advisory("heron", "9.0", "1!0.1"); err != nil {
		t.Errorf("an epoch counts first: %v", err)
	}
	if advisory("heron", "2.0", "2.0.0") == nil {
		t.Error("two spellings of one version bounded a range")
	}
	if advisory("wren", "1.0.0+a", "1.0.0+b") == nil {
		t.Error("build metadata does not order versions")
	}
}

func TestScanPackagesAreDistinctByEcosystemAndName(t *testing.T) {
	scan := func(entries string) error {
		_, err := Decode(OpScan, []byte(`{"day":0,"packages":[`+entries+`]}`))
		return err
	}
	if err := scan(`{"package":"libz","version":"1.0.0"},{"ecosystem":"wren","package":"libz","version":"1.0.0"}`); err != nil {
		t.Errorf("one name in two ecosystems: %v", err)
	}
	if scan(`{"package":"libz","version":"1.0.0"},{"ecosystem":"plain","package":"libz","version":"2.0.0"}`) == nil {
		t.Error("plain named and unnamed is one package")
	}
}

func TestYankAndFreeze(t *testing.T) {
	got, err := Decode(OpYank, []byte(`{"ecosystem":"heron","package":"libz","version":"2.0.0","day":9}`))
	if err != nil || got.(Yank).Version.String() != "2.0.0" || got.(Yank).Day != 9 {
		t.Errorf("yank: %+v, %v", got, err)
	}
	got, err = Decode(OpFreeze, []byte(`{"deployment_id":"d1","from":10,"until":10,"day":10}`))
	if want := (Freeze{DeploymentID: "d1", From: 10, Until: 10, Day: 10}); err != nil || got != want {
		t.Errorf("freeze: %+v, %v", got, err)
	}
	for _, body := range []string{
		`{"deployment_id":"d1","from":9,"until":12,"day":10}`,
		`{"deployment_id":"d1","from":12,"until":11,"day":10}`,
		`{"deployment_id":"d 1","from":12,"until":13,"day":10}`,
		`{"deployment_id":"d1","until":13,"day":10}`,
		`{"deployment_id":"d1","from":12,"day":10}`,
		`{"deployment_id":"d1","from":"12","until":13,"day":10}`,
		`{"deployment_id":"d1","from":12,"until":13,"day":10,"slots":1}`,
	} {
		if _, err := Decode(OpFreeze, []byte(body)); err == nil {
			t.Errorf("freeze accepted: %s", body)
		}
	}
	for _, body := range []string{
		`{"package":"libz","day":9}`, `{"package":"libz","version":"1","day":9}`,
		`{"package":"libz","version":"1.0.0","day":9,"x":1}`,
	} {
		if _, err := Decode(OpYank, []byte(body)); err == nil {
			t.Errorf("yank accepted: %s", body)
		}
	}
}

func TestEcosystemQuery(t *testing.T) {
	if q := ParseExposureQuery("ecosystem=heron"); q.Problem != "" || q.Ecosystem != version.Heron {
		t.Errorf("got %+v", q)
	}
	for _, raw := range []string{"ecosystem=", "ecosystem=pip", "ecosystem=Wren", "ecosystem=wren&ecosystem=wren"} {
		if q := ParseExposureQuery(raw); q.Problem == "" {
			t.Errorf("%q: accepted as %+v", raw, q)
		}
	}
}

// A key used against a stage 1 service must still match, so the fingerprint may not change.
func TestFingerprintIsThatOfStage1(t *testing.T) {
	got := NewRequest(Received{Op: OpRelease, Path: "/releases", Keys: []string{"k"},
		Body: []byte(` { "version":"1.0.0", "package":"libz", "day":0 } `)}).Fingerprint
	// SHA-256 of "/releases", a zero byte, "j" and the canonical body.
	want := sha256.Sum256([]byte("/releases\x00j{\"day\":0,\"package\":\"libz\",\"version\":\"1.0.0\"}"))
	if got != want {
		t.Error("the fingerprint algorithm changed")
	}
}
