package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/assets"
	"github.com/Foohx/akam-fw/tools/assistant/internal/backuploc"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/platform"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testhook"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// Backup location, backup and restore screens, settings (specs/installer.md).

// backupSuggestion is the folder the next backup would use and what to tell about it.
type backupSuggestion struct {
	Dir   string
	Cloud string // non-empty: the Documents folder is synced, the suggestion moved to the home folder
	Root  string
	Free  int64
}

// backupSuggest computes the folder of the next backup (the date folder gets its -N suffix here).
func (a *App) backupSuggest(now time.Time) backupSuggestion {
	base, cloud, fold, _ := a.backupBase(now)
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if fold {
		exists = backuploc.FoldedSet(backupNames(filepath.Dir(base)))
	}
	dir := backuploc.NextFree(base, exists)
	return backupSuggestion{Dir: dir, Cloud: cloud, Root: filepath.Dir(filepath.Dir(filepath.Dir(dir))), Free: platform.FreeSpace(filepath.Dir(dir))}
}

func gbText(n int64) string {
	if n < 0 {
		return "unknown"
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// backupLocationScreen proposes where the backup goes and lets the user keep it or choose another
// root folder (the "Akam backups/<camera>/<date>" part is always added). It returns false when the
// user cancels. The choice is kept in the state key backup_root.
func (a *App) backupLocationScreen() bool {
	for {
		s := a.backupSuggest(time.Now())
		a.UI.Blank()
		a.UI.Bold("Where should the backup of the camera be kept?")
		a.UI.Say("  The backup is the only way back to the original firmware, and it contains")
		a.UI.Say("  your Wi-Fi password in clear text. Keep it private and off cloud folders.")
		if s.Cloud != "" {
			a.UI.Warn(fmt.Sprintf("your Documents folder is inside %s, which copies files to the cloud: the suggestion is in your home folder instead.", s.Cloud))
		}
		a.UI.Say("")
		a.UI.Say("  Suggested:  " + s.Dir)
		a.UI.Say("  Free space: " + gbText(s.Free) + "   Private: the folders are made private to your account before anything is written")
		if a.UI.Dry() {
			a.UI.Say("  WOULD ask: use this folder, choose another folder, or cancel.")
			return true
		}
		i, err := a.UI.Pick("Backup folder:", []string{"Use this folder", "Choose another folder", "Cancel"})
		if err != nil || i == 2 {
			return false
		}
		if i == 0 {
			_ = a.St.Set("backup_root_ok", "1")
			return true
		}
		a.chooseBackupRoot()
	}
}

// chooseBackupRoot asks for another existing folder to hold "Akam backups".
func (a *App) chooseBackupRoot() {
	v, err := a.UI.Prompt("  Folder that will hold 'Akam backups' (it must exist; empty keeps the suggestion, 'default' goes back to it):", "")
	if err != nil || v == "" {
		return
	}
	a.setBackupRoot(v)
}

// setBackupRoot is the one place that validates and remembers the backup root (the menu and
// `backup-location DIR`): an existing folder, no control characters, not inside a git tree; a cloud-synced
// folder needs a yes (--yes answers it). "default" goes back to the suggestion. It returns whether the root is
// now the one asked for.
func (a *App) setBackupRoot(v string) bool {
	if v == "default" {
		if a.UI.Dry() {
			a.UI.Say("  WOULD go back to the suggested folder.")
			return true
		}
		_ = a.St.Unset("backup_root")
		a.UI.Say("  Back to the suggested folder.")
		return true
	}
	abs, err := filepath.Abs(v)
	if err != nil || hasControl(abs) {
		a.UI.Say("  That is not a usable path (no control characters, no line breaks).")
		return false
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		a.UI.Say("  " + ui.Sanitize(abs) + " is not an existing folder.")
		return false
	}
	if inGitTree(abs) {
		a.UI.Say("  That folder is inside a git repository: a backup there could be committed. Choose another one.")
		return false
	}
	why := backuploc.CloudReason(abs, osFacts())
	if why == "" {
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			why = backuploc.CloudReason(r, osFacts())
		}
	}
	if why != "" {
		a.UI.Warn(fmt.Sprintf("this folder looks like part of %s: its content may be copied to the cloud, with your Wi-Fi password in it.", why))
		if !a.Opt.Yes {
			if ok, _ := a.UI.AskYN("  Use it anyway?"); !ok {
				return false
			}
		}
	}
	if a.UI.Dry() {
		a.UI.Say("  WOULD keep the backups under " + ui.Sanitize(filepath.Join(abs, backuploc.Folder)) + ".")
		return true
	}
	if err := a.St.Set("backup_root", abs); err != nil {
		a.UI.Warn("cannot remember the folder: " + err.Error())
		return false
	}
	a.UI.Good("  The backups will be kept under " + ui.Sanitize(filepath.Join(abs, backuploc.Folder)) + ".")
	return true
}

// backupRootOverride is the root the user chose (state key backup_root), "" for the suggestion.
func (a *App) backupRootOverride() string {
	if testhook.Env("AKAM_BACKUP_ROOT") != "" || a.St == nil {
		return ""
	}
	r := a.St.Get("backup_root")
	if r == "" {
		return ""
	}
	if hasControl(r) {
		return ""
	}
	if st, err := os.Stat(r); err != nil || !st.IsDir() {
		return ""
	}
	return r
}

// backupKindAkam reports whether the backup folder was made over SSH from a camera that ran Akam
// (camera_info.txt carries the kind=akam marker). Such a backup holds the Akam APP, never the original.
func backupKindAkam(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "camera_info.txt"))
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.EqualFold(strings.TrimSpace(l), "kind=akam") {
			return true
		}
	}
	return false
}

// sumsCoverApp reports whether SHA256SUMS lists mtdblock7.bin (a file the check would otherwise skip).
func sumsCoverApp(sums string) bool {
	b, err := os.ReadFile(sums)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if len(l) > 66 && strings.TrimPrefix(strings.TrimLeft(l[64:], " "), "*") == "mtdblock7.bin" {
			return true
		}
	}
	return false
}

// backupProblem re-hashes a backup folder NOW and says what is wrong with it ("" when it verifies):
// APP dump and SHA256SUMS present, SHA256SUMS lists the APP and matches every file.
func backupProblem(d string) string {
	sums := filepath.Join(d, "SHA256SUMS")
	switch {
	case !exists(filepath.Join(d, "mtdblock7.bin")) || !exists(sums):
		return d + " has no mtdblock7.bin or SHA256SUMS"
	case !sha256sumCheck(d, sums):
		return "SHA256SUMS does not match the files in " + d
	case !sumsCoverApp(sums):
		return "SHA256SUMS in " + d + " does not list mtdblock7.bin"
	}
	return ""
}

// stockBackupProblem is backupProblem plus the kind: restoring or flashing from the stock backup needs
// the ORIGINAL APP, so a backup made over SSH from an Akam camera (kind=akam) never qualifies.
func stockBackupProblem(d string) string {
	if p := backupProblem(d); p != "" {
		return p
	}
	if backupKindAkam(d) {
		return d + " is a backup of a camera that ran Akam (kind=akam), not the original firmware"
	}
	return ""
}

// backupGate re-verifies the recorded backup NOW (SHA256SUMS re-hashed, not trusted from an earlier
// run) and returns its folder; "" with the reason when there is none that verifies.
func (a *App) backupGate() (dir, why string) {
	for _, key := range []string{"ssh_backup_dir", "backup_dir"} {
		d := a.St.Get(key)
		if d == "" {
			continue
		}
		if p := backupProblem(d); p != "" {
			why = p
			continue
		}
		return d, ""
	}
	if why == "" {
		why = "no backup of this camera is recorded"
	}
	return "", why
}

// flowBackupMenu is "Back up / restore".
func (a *App) flowBackupMenu() error {
	a.banner("Back up / restore - " + a.Cams.Name)
	items := []string{
		"Back up the camera now",
		"Restore the original firmware from a backup (red box)",
		"Check a backup folder (SHA256SUMS)",
		"Choose where backups are kept",
		"Back",
	}
	i, err := a.UI.Pick("What do you want to do?", items)
	if err != nil || i == 4 {
		return nil
	}
	switch i {
	case 0:
		return a.flowBackup()
	case 1:
		if !a.needCamera() {
			return nil
		}
		return a.cmdRestore()
	case 2:
		d, perr := a.UI.Prompt("  Backup folder to check ["+a.St.Get("backup_dir")+"]:", a.St.Get("backup_dir"))
		if perr != nil || d == "" {
			return nil
		}
		return a.checkBackupFolder(d)
	case 3:
		a.backupLocationScreen()
	}
	return nil
}

// checkBackupFolder verifies a folder read-only: the layout and SHA256SUMS.
func (a *App) checkBackupFolder(d string) error {
	abs, _ := filepath.Abs(d)
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return a.UI.Fail("not a folder: "+ui.Sanitize(abs), "")
	}
	if !a.backupCheck(abs) {
		return ui.ErrFailed
	}
	if sums := filepath.Join(abs, "SHA256SUMS"); !exists(sums) || !sha256sumCheck(abs, sums) {
		return a.UI.Fail("SHA256SUMS is missing or does not match the files in "+abs+".", "this backup is damaged: use your second copy.")
	}
	a.UI.Good("  " + abs + ": 8 partitions present, SHA256SUMS matches.")
	return nil
}

// flowBackup picks the route from what the camera runs and shows the location first.
func (a *App) flowBackup() error {
	if !a.needCamera() {
		return nil
	}
	kind := a.St.Get("camera_kind")
	if kind == "akam" {
		a.UI.Say("  Route: SSH (this camera runs Akam). It only reads the flash and needs no card.")
		a.UI.Say("  This saves what is on the camera now; it cannot recreate the original (stock) firmware.")
	} else {
		a.UI.Say("  Route: the maintenance telnet and the backup card (stock firmware). The card must be in the camera.")
	}
	if a.St.Get("backup_root_ok") == "" && !a.backupLocationScreen() {
		a.UI.Say("  Cancelled. Nothing was done.")
		return nil
	}
	return a.cmdBackup()
}

// flowSettings is the settings screen: backup folder, state folder, SD helper mode, licences.
func (a *App) flowSettings() error {
	for {
		a.UI.Blank()
		a.UI.Bold("Settings")
		s := a.backupSuggest(time.Now())
		a.UI.Say("  Backup folder:  " + filepath.Dir(filepath.Dir(s.Dir)) + "  (backups go to <this>/<camera>/<date>)")
		a.UI.Say("  State folder:   " + a.Cams.Base + "  (read-only here)")
		el := os.Getenv("AKAM_SD_ELEVATE")
		if el == "" {
			el = "(not set: the default helper of this system)"
		}
		a.UI.Say("  SD helper mode: " + el + "  (AKAM_SD_ELEVATE, shown, not edited)")
		i, err := a.UI.Pick("Settings:", []string{"Change the backup folder", "Licences (the software built into this program)", "Release source (where firmware is downloaded from)", "Back"})
		if err != nil || i == 3 {
			return nil
		}
		if i == 0 {
			a.backupLocationScreen()
			continue
		}
		if i == 2 {
			a.flowReleaseSource()
			continue
		}
		fmt.Fprint(a.out(), assets.Licenses())
	}
}

// flowBackupMenu2K is "Back up / restore" of the card-less 2K: the six-partition backup over SSH (the way back is the
// Akam SD card, see the 2K docs), the folder where backups are kept, and a check of a backup folder.
func (a *App) flowBackupMenu2K() error {
	a.banner("Back up - " + a.Cams.Name + " (2K)")
	s := a.backupSuggest(time.Now())
	a.UI.Say("  Backup folder: " + filepath.Dir(filepath.Dir(s.Dir)) + "  (the next backup goes to " + s.Dir + ")")
	i, err := a.UI.Pick("What do you want to do?", []string{"Back up the camera now (six partitions, read only)", "Choose where backups are kept", "Check a backup folder (SHA256SUMS)", "Back"})
	if err != nil || i == 3 {
		return nil
	}
	switch i {
	case 0:
		if !a.needCamera() {
			return nil
		}
		if a.St.Get("backup_root_ok") == "" && !a.backupLocationScreen() {
			a.UI.Say("  Cancelled. Nothing was done.")
			return nil
		}
		return a.cmdBackup2K()
	case 1:
		a.backupLocationScreen()
	case 2:
		d, perr := a.UI.Prompt("  Backup folder to check ["+a.St.Get("rot2k_backup")+"]:", a.St.Get("rot2k_backup"))
		if perr != nil || d == "" {
			return nil
		}
		abs, _ := filepath.Abs(d)
		if verr := appfs.VerifyBackupDir(abs); verr != nil {
			return a.UI.Fail(ui.Sanitize(abs)+": "+ui.Sanitize(verr.Error())+".", "this backup is damaged or incomplete: use your second copy.")
		}
		a.UI.Good("  " + ui.Sanitize(abs) + ": 6 partitions present, sizes and SHA256SUMS match.")
	}
	return nil
}
