//go:build unix

package appfs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Two dropbears touch /appfs: the listener (pid 452) and the per-connection session child of the PC's own connection
// (pid 28641, which sorts first and carries "-2 7"). Only the listener may be captured, and a process that exits
// during the scan must neither be captured nor make noise.
func TestHotCaptureKeepsTheDropbearListenerOnly(t *testing.T) {
	if !haveTools("sh") {
		t.Skip("sh missing")
	}
	dir := t.TempDir()
	proc, hd := filepath.Join(dir, "proc"), filepath.Join(dir, "hot")
	script := filepath.Join(dir, "akam_hot.sh")
	if err := os.WriteFile(script, []byte(hotHelper), 0o755); err != nil {
		t.Fatal(err)
	}
	add := func(pid, stat string, argv ...string) {
		d := filepath.Join(proc, pid)
		if err := os.MkdirAll(filepath.Join(d, "fd"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Symlink("/appfs/akam/dropbearmulti", filepath.Join(d, "exe"))
		_ = os.Symlink("/", filepath.Join(d, "cwd"))
		if err := os.WriteFile(filepath.Join(d, "maps"), []byte("00400000-00500000 r-xp 0 0 0 /appfs/akam/dropbearmulti\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if argv != nil {
			if err := os.WriteFile(filepath.Join(d, "cmdline"), []byte(strings.Join(argv, "\x00")+"\x00"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if stat != "" {
			if err := os.WriteFile(filepath.Join(d, "stat"), []byte(stat+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := []string{"dropbear", "-r", "/config/akam/key", "-p", "22", "-P", "/tmp/dropbear.pid", "-T", "3"}
	add("452", "452 (dropbear) S 1 452 452 0 -1 0", base...)
	add("28641", "28641 (dropbear) S 452 452 452 0 -1 0", append(append([]string{}, base...), "-2", "7")...)
	add("30000", "30000 (dropbear) S 452 452 452 0 -1 0", base...) // a child without the marker: found by its parent
	add("31000", "")                                               // exited during the scan: no cmdline
	cmd := exec.Command("sh", script, "capture")
	cmd.Env = append(os.Environ(), "AKAM_PROC="+proc, "AKAM_HOT_DIR="+hd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("capture failed: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "can't open") {
		t.Errorf("noise from a vanished process:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(hd, "cap.dropbear.452.argv")); err != nil {
		t.Errorf("the listener was not captured:\n%s", out)
	}
	for _, p := range []string{"28641", "30000", "31000"} {
		if _, err := os.Stat(filepath.Join(hd, "cap.dropbear."+p+".argv")); err == nil {
			t.Errorf("pid %s must not be captured", p)
		}
	}
}
