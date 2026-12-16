package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// What the options form applies is written in the change log of the camera (with the screen it came
// from), and `akam changes` reads it back as text, JSON and CSV, filtered.
func TestOptionChangesAreLoggedAndReadBack(t *testing.T) {
	e := formEnv(t)
	fs := &formSession{script: func(n int, spec ui.FormSpec) ui.FormResult {
		for _, c := range [][2]string{{"led.status", "off"}, {"isp.brightness", "10"}} {
			if _, err := spec.Apply(c[0], c[1]); err != nil {
				t.Errorf("apply %v: %v", c, err)
			}
		}
		return ui.FormResult{}
	}}
	expectRC(t, runForm(t, e, fs, ""), 0)
	log := filepath.Join(e.state, "cameras", "salon", "changes.jsonl")
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("no change log: %v", err)
	}
	if fi, _ := os.Stat(log); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	for _, want := range []string{`"setting":"led.status"`, `"to":"off"`, `"setting":"isp.brightness"`, `"to":"10"`, `"where":"Options"`, `"source":"assistant"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("log lacks %s:\n%s", want, b)
		}
	}
	r := e.run("", "--camera", "salon", "changes")
	expectRC(t, r, 0)
	contains(t, r.out, "led.status", "isp.brightness", "assistant")
	r = e.run("", "--camera", "salon", "changes", "--setting", "bright", "--format", "json")
	expectRC(t, r, 0)
	var rows []map[string]any
	if err := json.Unmarshal([]byte(r.out), &rows); err != nil || len(rows) != 1 || rows[0]["setting"] != "isp.brightness" {
		t.Errorf("json: %v %s", err, r.out)
	}
	r = e.run("", "--camera", "salon", "changes", "--format", "csv", "--since", "1d")
	expectRC(t, r, 0)
	contains(t, r.out, "time,setting,from,to,source,where", "led.status")
	expectRC(t, e.run("", "--camera", "salon", "changes", "--since", "soon"), 2)
	expectRC(t, e.run("", "--camera", "salon", "changes", "--format", "xml"), 2)
	expectRC(t, e.run("", "--camera", "salon", "changes", "--nope"), 2)
}

// A rehearsal writes no log.
func TestChangeLogNotWrittenInARehearsal(t *testing.T) {
	e := formEnv(t)
	fs := &formSession{script: func(n int, spec ui.FormSpec) ui.FormResult {
		spec.Apply("led.status", "off")
		return ui.FormResult{}
	}}
	t.Setenv("AKAM_FORCE_TTY", "1")
	runForm(t, e, fs, "")
	os.Remove(filepath.Join(e.state, "cameras", "salon", "changes.jsonl"))
	r := e.run("", "--dry-run", "--camera", "salon", "changes")
	expectRC(t, r, 0)
	contains(t, r.out, "No change recorded")
	if _, err := os.Stat(filepath.Join(e.state, "cameras", "salon", "changes.jsonl")); err == nil {
		t.Error("a rehearsal wrote the log")
	}
}
