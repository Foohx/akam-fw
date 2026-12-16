package kit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
)

func TestValidRepo(t *testing.T) {
	for _, ok := range []string{"Foohx/akam-fw", "a/b", "me/my-fork.v2", "me/.github", "a-b/c_d", "x1/y"} {
		if !kit.ValidRepo(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "a", "a/", "/b", "a/b/c", "a/..", "a/.", "a/b..c", "http://h/a/b", "h:1/a", "u@h/a", "a/b?x", "a/b#x", `a\b`, "a/b%2f", "a /b", "-a/b", "a-/b", "a--b/c"} {
		if kit.ValidRepo(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSourceFile(t *testing.T) {
	d := t.TempDir()
	if s, err := kit.ReadSource(d); s != "" || err != nil {
		t.Fatal(s, err)
	}
	if err := kit.WriteSource(d, "a/b"); err != nil {
		t.Fatal(err)
	}
	if s, _ := kit.ReadSource(d); s != "a/b" {
		t.Error(s)
	}
	if err := kit.WriteSource(d, "../x"); err == nil {
		t.Error("bad source written")
	}
	// a hand-edited file with a bad name is never used
	_ = os.WriteFile(filepath.Join(d, kit.SourceFile), []byte("https://evil/x\n"), 0o600)
	if _, err := kit.ReadSource(d); err == nil {
		t.Error("bad file accepted")
	}
	_ = kit.WriteSource(d, "")
	if s, err := kit.ReadSource(d); s != "" || err != nil {
		t.Error(s, err)
	}
}
