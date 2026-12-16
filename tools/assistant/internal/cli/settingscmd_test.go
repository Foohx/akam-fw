package cli_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsShowSetReset(t *testing.T) {
	e := newEnv(t)
	r := e.run("", "assistant-settings")
	expectRC(t, r, 0)
	contains(t, r.out, "poll ", "on", "poll_timeout_ms", "1500", "update_check", "ask")

	expectRC(t, e.run("", "assistant-settings", "set", "poll", "off"), 0)
	expectRC(t, e.run("", "assistant-settings", "set", "poll_timeout_ms", "900"), 0)
	r = e.run("", "assistant-settings", "show")
	contains(t, r.out, "off", "900")
	if _, err := os.Stat(filepath.Join(e.state, "settings")); err != nil {
		t.Errorf("settings file: %v", err)
	}

	r = e.run("", "assistant-settings", "set", "poll_timeout_ms", "9")
	expectRC(t, r, 1)
	expectRC(t, e.run("", "assistant-settings", "set", "nope", "1"), 1)
	expectRC(t, e.run("", "assistant-settings", "set", "poll"), 2)
	expectRC(t, e.run("", "assistant-settings", "wat"), 2)

	expectRC(t, e.run("", "assistant-settings", "reset", "poll"), 0)
	contains(t, e.run("", "assistant-settings").out, "poll             on")
}

func TestSettingsRehearsalWritesNothing(t *testing.T) {
	e := newEnv(t)
	before, _ := os.ReadFile(filepath.Join(e.state, "settings")) // the harness turns the probe off
	r := e.run("", "--dry-run", "assistant-settings", "set", "update_check", "on")
	expectRC(t, r, 0)
	contains(t, r.out, "WOULD set")
	if after, _ := os.ReadFile(filepath.Join(e.state, "settings")); string(after) != string(before) {
		t.Errorf("a rehearsal changed the settings file: %q -> %q", before, after)
	}
}
