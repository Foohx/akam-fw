//go:build akamtest

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// Extractions and exports never go into a backup folder: not the current one, not an old one, not through a
// link, not into a folder that does not exist yet below one.
func TestInsideBackupRoots(t *testing.T) {
	base := t.TempDir()
	cur := filepath.Join(base, "cur")
	old := filepath.Join(base, "old")
	out := filepath.Join(base, "out")
	for _, d := range []string{filepath.Join(cur, "salon", "20261101"), filepath.Join(old, "salon"), out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(out, "tobackup")
	if err := os.Symlink(filepath.Join(old, "salon"), link); err != nil {
		t.Fatal(err)
	}
	roots := []string{cur, old}
	for _, c := range []struct {
		name, d string
		want    bool
	}{
		{"current root", cur, true},
		{"below the current root", filepath.Join(cur, "salon", "20261101"), true},
		{"old root", old, true},
		{"below the old root", filepath.Join(old, "salon"), true},
		{"link to an old root", link, true},
		{"missing folder through a link", filepath.Join(link, "new"), true},
		{"outside", out, false},
		{"sibling with the same prefix", filepath.Join(base, "cur2"), false},
	} {
		if got := insideBackupRoots(c.d, roots); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if insideBackupRoots(out, []string{"", ""}) {
		t.Error("empty roots match everything")
	}
}
