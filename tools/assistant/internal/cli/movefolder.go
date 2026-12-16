package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backuploc"
	"github.com/Foohx/akam-fw/tools/assistant/internal/backups"
	"github.com/Foohx/akam-fw/tools/assistant/internal/platform"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// Changing the backup folder from the settings (screen 10b): the new folder is checked, and when the
// current one holds backups the user chooses what happens to them. The default copies, verifies and
// deletes nothing; Move deletes the old copies only after a verified copy and a typed confirmation.

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// folderCheck says whether a folder can hold the backups, in the words of the screen.
func (a *App) folderCheck(root string, need int64) (text string, warn bool) {
	free := platform.FreeSpace(root)
	parts := []string{"local disk"}
	if why := backuploc.CloudReason(root, osFacts()); why != "" {
		parts[0], warn = "inside "+ui.Sanitize(why)+" (copied to the cloud)", true
	}
	if free >= 0 {
		parts = append(parts, fmt.Sprintf("%d GB free", free/1e9))
		if need > 0 && free < need+backuploc.MinFreeBytes {
			warn = true
			parts = append(parts, "not enough room for the backups")
		}
	}
	f, err := os.CreateTemp(root, ".akam-write-test-")
	if err != nil {
		return strings.Join(append(parts, "not writable"), ", "), true
	}
	f.Close()
	_ = os.Remove(f.Name())
	return strings.Join(append(parts, "writable"), ", "), warn
}

// moveBackupFolder asks for the new folder, sets it, and offers to bring the existing backups along.
func (a *App) moveBackupFolder(bd ui.Boarder) {
	oldRoot, oldOverride := a.backupScanRoot(), a.St.Get("backup_root")
	changed := false
	a.boardAction(bd, "Backup folder", func() error {
		v, err := a.UI.Prompt("  New folder that will hold 'Akam backups' (it must exist; 'default' goes back to the suggestion; empty: cancel):", "")
		if err != nil || strings.TrimSpace(v) == "" {
			return nil
		}
		changed = a.setBackupRoot(strings.TrimSpace(v))
		return nil
	})
	newRoot := a.backupScanRoot()
	if !changed || oldRoot == "" || newRoot == "" || newRoot == oldRoot {
		return
	}
	plan, err := backups.PlanMigration(oldRoot, newRoot)
	if err != nil { // the same folder under another name, or nested: go back to the folder in use
		a.boardAction(bd, "Backup folder", func() error {
			if oldOverride == "" {
				_ = a.St.Unset("backup_root")
			} else {
				_ = a.St.Set("backup_root", oldOverride)
			}
			a.UI.Say("  That folder cannot be used: " + ui.Sanitize(err.Error()) + ". The backup folder was not changed.")
			return nil
		})
		return
	}
	if len(plan.Items) == 0 {
		return // nothing to bring along
	}
	check, warn := a.folderCheck(newRoot, plan.Bytes)
	d := screens.MoveFolder{New: tilde(newRoot), Check: check, Warn: warn,
		Counts: plural(plan.Cameras, "camera", "cameras") + ", " + plural(len(plan.Items), "backup", "backups") + ", " + sizeText(plan.Bytes)}
	b := ui.Board{Frame: screens.MoveFolderScreen(d), Help: []string{
		"Copy, verify, keep the old folder: every file is copied, read back and compared, and nothing is deleted.",
		"Move: the same, then the old copies are deleted after you type delete. Leave them: the old folder is not touched and is no longer listed here."}}
	for _, c := range screens.MoveChoices {
		b.Rows = append(b.Rows, ui.BoardRow{ID: c.Label})
	}
	bd.SetBoard(b)
	key, row, err := bd.BoardKey()
	choice := 3
	if err == nil && key == "enter" && row >= 0 && row < 4 {
		choice = row
	}
	switch choice {
	case 0, 1:
		a.boardAction(bd, "Copy the backups", func() error { return a.runMigration(plan, choice == 1) })
	case 2:
		a.boardAction(bd, "Backup folder", func() error {
			if err := a.St.Set(keyOldRoot, oldRoot); err != nil {
				a.UI.Warn("cannot remember the old folder: " + err.Error())
			}
			a.UI.Say("  The backups stay where they are, in " + ui.Sanitize(tilde(oldRoot)) + ". New backups go to " + ui.Sanitize(tilde(newRoot)) + ".")
			return nil
		})
	default: // cancel: back to the folder that was in use
		a.boardAction(bd, "Backup folder", func() error {
			if oldOverride == "" {
				_ = a.St.Unset("backup_root")
			} else {
				_ = a.St.Set("backup_root", oldOverride)
			}
			a.UI.Say("  The backup folder was not changed.")
			return nil
		})
	}
}

// runMigration copies and verifies, then (move) deletes the old copies after a typed confirmation.
func (a *App) runMigration(plan backups.Plan, move bool) error {
	if a.UI.Dry() {
		a.UI.Say(fmt.Sprintf("  WOULD copy %d backups (%s) to %s, verify them, and %s.", len(plan.Items), sizeText(plan.Bytes), ui.Sanitize(tilde(plan.ToTop)),
			map[bool]string{true: "ask before deleting the old ones", false: "keep the old ones"}[move]))
		return nil
	}
	if free := platform.FreeSpace(filepath.Dir(plan.ToTop)); free >= 0 && free < plan.Bytes+backuploc.MinFreeBytes {
		return a.UI.Fail("the new folder has "+gbText(free)+" free, the backups need "+sizeText(plan.Bytes)+".", "free some space or choose another folder.")
	}
	a.Log.Line("MIGRATE backups %d from %s to %s", len(plan.Items), plan.FromTop, plan.ToTop)
	last := -1
	copied, err := plan.Run(a.ctxOrBackground(), func(done, total int64) {
		if total <= 0 {
			return
		}
		if pct := int(done * 100 / total); pct != last {
			last = pct
			a.UI.Progress("Copying and verifying the backups", pct)
		}
	})
	a.UI.ProgressClose()
	if err != nil {
		return a.UI.Fail("the copy stopped: "+err.Error(), "what was already copied is kept and verified; nothing was deleted. Start again to finish.")
	}
	a.UI.Good(fmt.Sprintf("  %s copied and verified in %s.", plural(len(copied), "backup", "backups"), ui.Sanitize(tilde(plan.ToTop))))
	if !move {
		a.UI.Say("  The old folder was not changed.")
		return nil
	}
	a.UI.Say("  The old copies in " + ui.Sanitize(tilde(plan.FromTop)) + " can now be deleted: each one has a verified copy.")
	ans, err := a.UI.Prompt("  Type delete to remove the old copies (empty: keep them):", "")
	if err != nil || strings.TrimSpace(ans) != "delete" {
		a.UI.Say("  The old copies were kept.")
		return nil
	}
	n, err := backups.RemoveSources(copied)
	if err != nil {
		return a.UI.Fail("deleted "+plural(n, "backup", "backups")+" and stopped: "+err.Error(), "the rest stays in both folders.")
	}
	a.UI.Good("  " + plural(n, "old copy", "old copies") + " deleted.")
	return nil
}

// keyOldRoot is the state key of a backup folder whose backups stay listed ("Leave them where they are").
const keyOldRoot = "backup_old_root"

// oldBackupRoots are the other folders whose backups are still listed (existing folders only, never the
// current one).
func (a *App) oldBackupRoots() []string {
	r := a.St.Get(keyOldRoot)
	if r == "" || hasControl(r) || r == a.backupScanRoot() {
		return nil
	}
	if st, err := os.Stat(r); err != nil || !st.IsDir() {
		return nil
	}
	return []string{r}
}
