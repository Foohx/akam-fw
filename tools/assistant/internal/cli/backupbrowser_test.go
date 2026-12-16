package cli_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/cli"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/squashfs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/state"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// extraHooks lets a test add hooks (the camera API, the reboot) to the scripted session.
var extraHooks func(h *cli.Hooks)

const wpaSecret = "correct-horse-battery"

// makeBrowsableBackup writes a 2K backup of salon whose appfs is a squashfs with /etc/wpa_supplicant.conf.
func makeBrowsableBackup(t *testing.T, e *env, date string) string {
	t.Helper()
	conf := &squashfs.Node{Name: "wpa_supplicant.conf", Type: squashfs.TypeFile, Mode: 0o600,
		Data: []byte("ssid=\"home\"\npsk=\"" + wpaSecret + "\"\nkey_mgmt=WPA-PSK\n")}
	etc := squashfs.NewDir("etc", 0o755)
	etc.Children = []*squashfs.Node{conf}
	root := squashfs.NewDir("", 0o755)
	root.Children = []*squashfs.Node{etc}
	img, _, err := squashfs.Build(root, squashfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.akamBackups(), "salon", date)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for i, sz := range appfs.Layout() {
		name := fmt.Sprintf("mtd%d.bin", i)
		p := filepath.Join(dir, name)
		var head []byte
		if i == 3 {
			head = img
		}
		if err := os.WriteFile(p, head, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, int64(sz)); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "camera_info.txt"), []byte("model=rot2k\nkind=cardless-appfs\nsource=ssh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// bkTreeHash is a digest of every path, size and content under dir (to prove nothing changed).
func bkTreeHash(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		fi, _ := d.Info()
		fmt.Fprintf(h, "%s %d %v\n", p, fi.Size(), fi.ModTime().UnixNano())
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			h.Write(b)
		}
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil))
}

func runScriptIn(t *testing.T, e *env, stdin string, seq ...keyRow) (*scriptSession, result) {
	t.Helper()
	return runScriptSlow(t, e, stdin, 0, seq...)
}

// runScriptSlow is runScriptIn with a pause before each key.
func runScriptSlow(t *testing.T, e *env, stdin string, delay time.Duration, seq ...keyRow) (*scriptSession, result) {
	t.Helper()
	t.Setenv("AKAM_FORCE_TTY", "1")
	ss := &scriptSession{seq: seq, delay: delay}
	h := e.hooks()
	if extraHooks != nil {
		extraHooks(&h)
	}
	h.UI = func(o *cli.Options, st cli.Streams, log *state.Log, secrets *state.Secrets, dry bool) ui.UI {
		p := cli.NewPlainUI(o, st, log, secrets, dry)
		ss.boardSession = &boardSession{Plain: p}
		return scriptOuter{p, ss}
	}
	if _, err := os.Stat(filepath.Join(e.state, "cameras", "salon", "state")); err != nil {
		stdin = "\n" + stdin // the first run asks to register the camera: No
	}
	return ss, runWith(e, h, stdin, append(e.base(), "--camera", "salon")...)
}

// From the dashboard (b) down to a file: the list, the partitions, the folders, the viewer. The secret is
// hidden on screen, never reaches the log, and nothing in the backup folder changed.
func TestBackupBrowserWalksToAFileAndHidesTheSecret(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	dir := makeBrowsableBackup(t, e, "20261128")
	before := bkTreeHash(t, e.akamBackups())
	ss, r := runScriptIn(t, e, "",
		keyRow{"b", 0}, keyRow{"enter", 0}, keyRow{"enter", 3}, keyRow{"enter", 0}, keyRow{"enter", 1},
		keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	frames := ss.allFrames()
	for _, want := range []string{"Backups", "2026-11-28", "mtd3.bin", "browse", "squashfs", "etc", "wpa_supplicant.conf", "psk=\"••••", "secrets hidden", "has secrets"} {
		if !strings.Contains(frames, want) {
			t.Errorf("screens lack %q", want)
		}
	}
	if strings.Contains(frames, wpaSecret) || strings.Contains(r.out+r.err, wpaSecret) {
		t.Error("the secret reached the screen or the output")
	}
	_ = filepath.WalkDir(e.state, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), wpaSecret) {
				t.Errorf("the secret is in %s", p)
			}
		}
		return nil
	})
	if after := bkTreeHash(t, e.akamBackups()); after != before {
		t.Errorf("the backup folder changed (%s)", dir)
	}
}

// e exports a partition file to the folder the user types; a second export never replaces the first.
func TestBackupBrowserExportsAPartition(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	dir := makeBrowsableBackup(t, e, "20261128")
	dest := t.TempDir()
	before := bkTreeHash(t, e.akamBackups())
	_, r := runScriptIn(t, e, dest+"\n"+dest+"\n",
		keyRow{"b", 0}, keyRow{"enter", 0}, keyRow{"e", 3}, keyRow{"e", 3}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	want, _ := os.ReadFile(filepath.Join(dir, "mtd3.bin"))
	for _, n := range []string{"mtd3.bin", "mtd3-2.bin"} {
		got, err := os.ReadFile(filepath.Join(dest, n))
		if err != nil || string(got) != string(want) {
			t.Errorf("%s: exported %v err %v", n, len(got), err)
		}
	}
	if after := bkTreeHash(t, e.akamBackups()); after != before {
		t.Error("the backup folder changed")
	}
}

// D deletes a backup only after the word delete is typed.
func TestBackupBrowserDeleteNeedsTheWord(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	dir := makeBrowsableBackup(t, e, "20261128")
	_, r := runScriptIn(t, e, "no\n", keyRow{"b", 0}, keyRow{"D", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("deleted without the word")
	}
	_, r = runScriptIn(t, e, "delete\n", keyRow{"b", 0}, keyRow{"D", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("the backup is still there after typing delete:\n%s\n%s", r.out, r.err)
	}
}
