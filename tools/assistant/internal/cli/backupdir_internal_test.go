//go:build akamtest

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// inGitTree stops at a GIT_CEILING_DIRECTORIES entry like git does.
func TestInGitTreeHonoursTheCeiling(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", "")
	if !inGitTree(sub) {
		t.Fatal("without a ceiling the folder is in the tree")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", root)
	if inGitTree(sub) {
		t.Error("the ceiling is the repository: git does not look there")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", "/nonexistent:"+root+":/other")
	if inGitTree(sub) {
		t.Error("the ceiling in a list was ignored")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Join(root, "a", "b", "c"))
	if !inGitTree(sub) {
		t.Error("a ceiling that is not above the folder must not hide the repository")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", "relative/dir:"+filepath.Dir(root))
	if !inGitTree(sub) {
		t.Error("a ceiling above the repository must not hide it")
	}
}
