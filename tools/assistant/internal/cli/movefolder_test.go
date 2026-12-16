package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func camState(t *testing.T, e *env) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(e.state, "cameras", "salon", "state"))
	return string(b)
}

// Changing the backup folder with backups in the old one: copy and verify keeps the old folder, move
// deletes it only after the typed word, cancel puts the old folder back.
func TestMoveBackupFolder(t *testing.T) {
	for _, c := range []struct {
		name           string
		choice         keyRow
		stdinTail      string
		newHas, oldHas bool
		rootIsNew      bool
	}{
		{"copy keeps the old folder", keyRow{"enter", 0}, "", true, true, true},
		{"move without the word keeps it", keyRow{"enter", 1}, "no\n", true, true, true},
		{"move with the word deletes the old copies", keyRow{"enter", 1}, "delete\n", true, false, true},
		{"leave them", keyRow{"enter", 2}, "", false, true, true},
		{"cancel goes back", keyRow{"esc", 0}, "", false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.rememberCamera("salon", "127.0.0.1")
			old := makeBrowsableBackup(t, e, "20261128")
			newRoot := t.TempDir()
			_, r := runScriptIn(t, e, newRoot+"\n"+c.stdinTail,
				keyRow{"s", 0}, keyRow{"enter", 0}, c.choice, keyRow{"esc", 0}, keyRow{"esc", 0})
			expectRC(t, r, 0)
			copyDir := filepath.Join(newRoot, "Akam backups", "salon", "20261128")
			if _, err := os.Stat(filepath.Join(copyDir, "mtd3.bin")); (err == nil) != c.newHas {
				t.Errorf("new folder has the backup: %v, want %v\n%s", err == nil, c.newHas, r.out)
			}
			if _, err := os.Stat(filepath.Join(old, "mtd3.bin")); (err == nil) != c.oldHas {
				t.Errorf("old folder has the backup: %v, want %v", err == nil, c.oldHas)
			}
			if got := strings.Contains(camState(t, e), "backup_root="+newRoot); got != c.rootIsNew {
				t.Errorf("backup_root is the new folder: %v, want %v\n%s", got, c.rootIsNew, camState(t, e))
			}
			if c.newHas {
				if a, _ := os.ReadFile(filepath.Join(copyDir, "mtd3.bin")); len(a) == 0 {
					t.Error("empty copy")
				}
			}
		})
	}
}

// With no backup in the old folder the new one is simply used, with no migration screen.
func TestMoveBackupFolderWithNothingToMove(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	newRoot := t.TempDir()
	ss, r := runScriptIn(t, e, newRoot+"\n", keyRow{"s", 0}, keyRow{"enter", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if strings.Contains(ss.allFrames(), "Bring them along") {
		t.Error("the migration screen was shown with nothing to move")
	}
	if !strings.Contains(camState(t, e), "backup_root="+newRoot) {
		t.Error("the new folder was not kept")
	}
}

// "Leave them where they are": the old folder is untouched and its backups are still listed (and counted
// on the dashboard) next to the ones of the new folder.
func TestLeavingBackupsKeepsThemListed(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	makeBrowsableBackup(t, e, "20200102")
	newRoot := t.TempDir()
	ss, r := runScriptIn(t, e, newRoot+"\n",
		keyRow{"s", 0}, keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"esc", 0}, // leave them, back to the dashboard
		keyRow{"b", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	frames := ss.allFrames()
	for _, w := range []string{"2020-01-02", "old folder", "years ago"} {
		if !strings.Contains(frames, w) {
			t.Errorf("screens lack %q", w)
		}
	}
	if !strings.Contains(camState(t, e), "backup_old_root=") {
		t.Errorf("the old folder was not remembered:\n%s", camState(t, e))
	}
}

// / keeps the backups that match a word; an empty word shows all again.
func TestBackupListFilter(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	makeBrowsableBackup(t, e, "20200102")
	makeBrowsableBackup(t, e, "20210304")
	ss, r := runScriptIn(t, e, "2021\n\n", keyRow{"b", 0}, keyRow{"/", 0}, keyRow{"/", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	var filtered, full int
	for _, b := range ss.boards {
		txt := frameText(b)
		if strings.Contains(txt, "filter: 2021") {
			filtered++
			if strings.Contains(txt, "2020-01-02") || !strings.Contains(txt, "2021-03-04") {
				t.Errorf("filter result:\n%s", txt)
			}
		}
		if strings.Contains(txt, "2020-01-02") && strings.Contains(txt, "2021-03-04") {
			full++
		}
	}
	if filtered == 0 || full < 2 {
		t.Errorf("filtered boards %d, full boards %d", filtered, full)
	}
}

// A new folder that is only another name for the current one (a link) is refused before anything is
// offered: Move would otherwise delete the one copy of the backups.
func TestMoveBackupFolderRefusesAnAlias(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	old := makeBrowsableBackup(t, e, "20261128")
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Dir(e.akamBackups()), alias); err != nil {
		t.Skip("no symlinks")
	}
	ss, r := runScriptIn(t, e, alias+"\n", keyRow{"s", 0}, keyRow{"enter", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if strings.Contains(ss.allFrames(), "Bring them along") {
		t.Error("the migration was offered for the same folder")
	}
	if _, err := os.Stat(filepath.Join(old, "mtd3.bin")); err != nil {
		t.Error("the backup is gone")
	}
	if strings.Contains(camState(t, e), "backup_root="+alias) {
		t.Errorf("the alias was kept as the backup folder:\n%s", camState(t, e))
	}
}
