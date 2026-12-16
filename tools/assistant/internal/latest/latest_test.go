package latest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSaveLoadAndFresh(t *testing.T) {
	d := t.TempDir()
	if c := Load(d); len(c.Versions) != 0 {
		t.Fatalf("empty dir: %+v", c)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := Cache{Repo: "Foohx/akam-fw", Checked: now, Models: []string{"rot2k", "indoor", "empty"}, Versions: map[string]string{"rot2k": "2.4.0", "indoor": "1.4.2"}}
	if err := Save(d, c); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(d, File)); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
	got := Load(d)
	if got.For("Foohx/akam-fw", "rot2k") != "2.4.0" || got.For("other/source", "rot2k") != "" || got.For("Foohx/akam-fw", "none") != "" {
		t.Errorf("for: %+v", got)
	}
	repo := "Foohx/akam-fw"
	if !got.Fresh(now.Add(time.Hour), repo, []string{"rot2k", "indoor"}) {
		t.Error("an hour old must be fresh")
	}
	if got.Fresh(now.Add(25*time.Hour), repo, nil) {
		t.Error("25 hours old must not be fresh")
	}
	if got.Fresh(now.Add(time.Hour), "other/source", nil) {
		t.Error("another source must not be fresh")
	}
	if got.Fresh(now.Add(time.Hour), repo, []string{"rot2k", "new-model"}) {
		t.Error("a model that was never asked must not be fresh")
	}
	if !got.Fresh(now.Add(time.Hour), repo, []string{"empty"}) {
		t.Error("a model asked but with no release must stay fresh for the day")
	}
	if got.Fresh(now.Add(-3*time.Hour), repo, nil) {
		t.Error("a date in the future must not be fresh")
	}
}

func TestDamagedFileIsNotTrusted(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, File), []byte(`{"repo":"a/b","checked":"2026-12-10T00:00:00Z","versions":{"rot2k":"2.4.0","bad model":"1.0.0","x1":"1.0.0\u001b[2J","ok-1":"9.9.9"}}`), 0o600)
	c := Load(d)
	if len(c.Versions) != 2 || c.Versions["rot2k"] != "2.4.0" || c.Versions["ok-1"] != "9.9.9" {
		t.Errorf("versions: %v", c.Versions)
	}
	os.WriteFile(filepath.Join(d, File), []byte("{nope"), 0o600)
	if c := Load(d); len(c.Versions) != 0 {
		t.Errorf("broken file: %+v", c)
	}
}
