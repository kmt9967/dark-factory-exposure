package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"exposure/internal/wire"
)

// reimport exports the service and continues on a fresh one that imported the document, after a
// client parsed it and wrote it again.
func (g *rig) reimport() {
	g.t.Helper()
	doc, err := g.s.Export()
	if err != nil {
		g.t.Fatal(err)
	}
	var parsed any
	if err := json.Unmarshal(doc, &parsed); err != nil {
		g.t.Fatal(err)
	}
	again, _ := json.MarshalIndent(parsed, "", "  ")
	g.s.Close()
	g.dir = g.t.TempDir()
	g.open()
	if err := g.s.Import(again); err != nil {
		g.t.Fatal(err)
	}
}

func TestRefusedImportsChangeNothing(t *testing.T) {
	g := newRig(t)
	g.release("libz", 3, "1.0.0")
	doc, _ := g.s.Export()
	edit := func(f func(map[string]any)) string {
		var d map[string]any
		json.Unmarshal(doc, &d)
		f(d)
		out, _ := json.Marshal(d)
		return string(out)
	}
	block := func(d map[string]any) string { return d["blocks"].([]any)[0].(string) }
	for name, bad := range map[string]string{
		"empty": "", "null": "null", "object": "{}", "array": "[]", "text": "hello",
		"reset body": smallFleet,
		"truncated":  string(doc[:len(doc)-2]),
		"trailing":   string(doc) + "{}",
		"field more": edit(func(d map[string]any) { d["note"] = 1 }),
		"field less": edit(func(d map[string]any) { delete(d, "checksum") }),
		"version":    edit(func(d map[string]any) { d["version"] = 2 }),
		"no blocks":  edit(func(d map[string]any) { d["blocks"] = []any{} }),
		"null block": edit(func(d map[string]any) { d["blocks"] = nil }),
		"doubled":    edit(func(d map[string]any) { d["blocks"] = append(d["blocks"].([]any), block(d)) }),
		"changed": edit(func(d map[string]any) {
			b := []byte(block(d))
			b[20] ^= 1
			d["blocks"] = []any{string(b)}
		}),
	} {
		if err := g.s.Import([]byte(bad)); !errors.Is(err, ErrDocument) {
			t.Errorf("%s: %v", name, err)
		}
	}
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.0","day":3}`), 409, "already_released")
	g.restart()
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.0","day":3}`), 409, "already_released")
}

func TestResetAndImportSurviveARestart(t *testing.T) {
	g := newRig(t)
	g.release("libz", 8, "1.0.0")
	doc, _ := g.s.Export()
	g.reset(smallFleet)
	g.restart()
	g.body(g.s.Summary(opsToken), 200, `{"day":0,"open_exposures":0,"overdue":0,"exploited_open":0,"risk":0}`)
	if err := g.s.Import(doc); err != nil {
		t.Fatal(err)
	}
	g.release("libz", 9, "1.1.0")
	g.restart()
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.0","day":9}`), 409, "already_released")
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.1.0","day":9}`), 409, "already_released")
}

func TestExportFollowsTheState(t *testing.T) {
	g := newRig(t)
	first, _ := g.s.Export()
	again, _ := g.s.Export()
	g.release("libz", 1, "1.0.0")
	after, _ := g.s.Export()
	if string(first) != string(again) || string(first) == string(after) {
		t.Error("an export must change exactly when the state does")
	}
	if strings.Contains(string(after), "token\"") {
		t.Error("an export shows a token")
	}
}

func TestAServiceWithoutResetKnowsNobody(t *testing.T) {
	g := &rig{t: t, dir: filepath.Join(t.TempDir(), "new", "folder")}
	g.open()
	g.want(g.s.Summary(opsToken), 401, "unauthenticated")
	g.reimport()
	g.want(g.s.Summary(opsToken), 401, "unauthenticated")
	g.s.Close()
}

// A change that cannot be stored is refused and leaves no trace, and the service goes on.
func TestNothingChangesWhenStorageFails(t *testing.T) {
	g := newRig(t)
	g.release("libz", 1, "1.0.0")
	if err := os.RemoveAll(g.dir); err != nil {
		t.Fatal(err)
	}
	fleet, _ := wire.DecodeFleet([]byte(smallFleet))
	if err := g.s.Reset(fleet); err == nil || errors.Is(err, ErrDocument) {
		t.Fatalf("reset without a folder: %v", err)
	}
	g.want(g.post(feedToken, "releases", "", `{"package":"libz","version":"1.0.0","day":1}`), 409, "already_released")
}

func TestAnAnswerThatCannotBeStoredIsNotGiven(t *testing.T) {
	g := newRig(t)
	body := `{"package":"libz","version":"1.0.0","day":4}`
	g.s.Close() // the file takes no more writes
	g.want(g.postKey(feedToken, "releases", "", "k", body), 503, "unavailable")
	g.body(g.s.Summary(opsToken), 200, `{"day":0,"open_exposures":0,"overdue":0,"exploited_open":0,"risk":0}`)
	g.open()
	g.want(g.postKey(feedToken, "releases", "", "k", body), 201, "")
}

// §2: every answer sent stays true after a kill. The child prints each key after its answer; the
// parent kills it at an arbitrary moment and looks for all of them.
func TestAnswersSurviveAKill(t *testing.T) {
	if dir := os.Getenv("CORE_KILL_DIR"); dir != "" {
		killedChild(t, dir)
		return
	}
	for round := range 5 {
		dir := t.TempDir()
		child := exec.Command(os.Args[0], "-test.run=^TestAnswersSurviveAKill$")
		child.Env = append(os.Environ(), "CORE_KILL_DIR="+dir)
		out, err := child.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		var answers []string
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			answers = append(answers, lines.Text())
			if len(answers) == 200+137*round {
				child.Process.Kill()
			}
		}
		child.Wait()
		if len(answers) < 200 {
			t.Fatalf("the child stopped after %d answers: %v", len(answers), answers)
		}
		g := &rig{t: t, dir: dir}
		g.open()
		for i, want := range answers {
			if strings.HasPrefix(want, "{") { // the last line may be cut short
				r := g.postKey(feedToken, "releases", "", fmt.Sprint("k", i), killRelease(i))
				if r.Status != 201 || !strings.HasPrefix(string(r.Body), want) {
					t.Fatalf("answer %d was %s, is now %d %s", i, want, r.Status, r.Body)
				}
			}
		}
		g.s.Close()
	}
}

func killRelease(i int) string {
	return fmt.Sprintf(`{"package":"libz","version":"1.0.%d","day":%d}`, i, i/10)
}

func killedChild(t *testing.T, dir string) {
	g := &rig{t: t, dir: dir}
	g.open()
	g.reset(smallFleet)
	for i := 0; ; i++ {
		r := g.postKey(feedToken, "releases", "", fmt.Sprint("k", i), killRelease(i))
		os.Stdout.Write(append(r.Body, '\n'))
	}
}

// Documents exported by stage 1 of the service must stay importable. This one was written by its
// revision 366c332 and is never written anew, so a change of the stored form that breaks it shows
// here.
func TestAnEarlierExportIsStillRead(t *testing.T) {
	doc, err := os.ReadFile("testdata/export-stage-1.json")
	if err != nil {
		t.Fatal(err)
	}
	g := newRig(t)
	if err := g.s.Import(doc); err != nil {
		t.Fatal(err)
	}
	g.body(g.s.Summary(opsToken), 200, `{"day":7,"open_exposures":2,"overdue":0,"exploited_open":2,"risk":4500}`)
	for i, e := range g.exposures() {
		want := []wire.ExposureView{
			{DeploymentID: "d1", AdvisoryID: "A1", Ecosystem: "plain", Package: "libz", Version: "1.0.0", FixBy: 90, Exploited: true},
			{DeploymentID: "d2", AdvisoryID: "A1", Ecosystem: "plain", Package: "libz", Version: "1.1.0", FixBy: 90, Exploited: true},
		}[i]
		if e != want {
			t.Errorf("%+v, want %+v", e, want)
		}
	}
	g.body(g.postKey(opsToken, "plans", "", "plan-1", `{"day":1,"slots":36}`), 201,
		`{"plan":{"day":1,"slots":36,"upgrades":[{"deployment_id":"d3","package":"libz","version":"1.2.0"}]}}`)
	g.want(g.post(feedToken, "releases", "", release100), 401, "unauthenticated")
	g.want(g.postKey("feed-2", "releases", "", "stale", `{"package":"libz","version":"9.0.0","day":1}`), 409, "stale_time")
	g.want(g.post(opsToken, "tokens", "", `{"role":"scanner","token":"feed-token","day":7}`), 409, "token_taken")
	g.want(g.post(opsToken, "plans", "", `{"day":7,"slots":1}`), 409, "already_planned")
	in := g.s.state.plannerInput(8, 1)
	if in.PastSlots != [7]int64{0: 12, 1: 36} || in.PastPlans != [7]int{0: 1, 1: 1} {
		t.Errorf("past slots %v in plans %v", in.PastSlots, in.PastPlans)
	}
}
