package backups

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/squashfs"
)

func file(name string, mode uint16, data string) *squashfs.Node {
	return &squashfs.Node{Name: name, Type: squashfs.TypeFile, Mode: mode, Data: []byte(data)}
}

// appBackup makes a 2K backup whose appfs (mtd3) is a real squashfs image.
func appBackup(t *testing.T, manifest bool) Backup {
	t.Helper()
	etc := squashfs.NewDir("etc", 0o755)
	etc.Children = []*squashfs.Node{
		squashfs.NewDir("init.d", 0o755),
		file("MANIFEST.txt", 0o644, "x=1\n"),
		file("passwd", 0o644, "root:x:0:0:root:/root:/bin/sh\nadmin:$1$abcdefgh$ZZZZZZZZZZZZZZ:100:100::/home:/bin/sh\n"),
		file("wpa_supplicant.conf", 0o600, "ctrl_interface=/var/run/wpa_supplicant\nnetwork={\n    ssid=\"home-wifi\"\n    psk=\"correct horse battery\"\n    key_mgmt=WPA-PSK\n}\n"),
		{Name: "resolv.conf", Type: squashfs.TypeSymlink, Mode: 0o777, Target: "/tmp/resolv.conf"},
		file("blob.bin", 0o644, "\x00\x01\x02\x03binary\xff"),
		file("nul.txt", 0o644, "reserved on Windows"),
	}
	root := squashfs.NewDir("", 0o755)
	root.Children = []*squashfs.Node{etc}
	if manifest {
		la := squashfs.NewDir("akam", 0o755)
		la.Children = []*squashfs.Node{file("MANIFEST.txt", 0o644, "akam_version=2.3.1\nbuild_date=x\n")}
		local := squashfs.NewDir("local", 0o755)
		local.Children = []*squashfs.Node{la}
		root.Children = append(root.Children, local)
	}
	img, _, err := squashfs.Build(root, squashfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "20261128")
	mk(t, dir, Layout2K, map[int]string{3: string(img)}, true)
	b, ok := Read(dir)
	if !ok {
		t.Fatal("not a backup")
	}
	return b
}

func TestBrowseListViewMask(t *testing.T) {
	b := appBackup(t, true)
	app, _ := b.AppPartition()
	if app.Type != "squashfs" || app.File != "mtd3.bin" {
		t.Fatalf("app partition: %+v", app)
	}
	s, err := OpenSquash(b.Dir, app)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	es, err := s.List("/etc")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name)
	}
	if strings.Join(names, " ") != "init.d blob.bin MANIFEST.txt nul.txt passwd resolv.conf wpa_supplicant.conf" {
		t.Errorf("order: %v", names)
	}
	by := map[string]Entry{}
	for _, e := range es {
		by[e.Name] = e
	}
	if !by["init.d"].Dir || !by["resolv.conf"].Link || by["resolv.conf"].Target != "/tmp/resolv.conf" {
		t.Errorf("kinds: %+v", by)
	}
	if by["wpa_supplicant.conf"].Mode != "-rw-------" || by["init.d"].Mode != "drwxr-xr-x" {
		t.Errorf("modes: %q %q", by["wpa_supplicant.conf"].Mode, by["init.d"].Mode)
	}
	if !by["wpa_supplicant.conf"].Secrets || !by["passwd"].Secrets || by["MANIFEST.txt"].Secrets {
		t.Errorf("secret flags: wpa=%v passwd=%v manifest=%v", by["wpa_supplicant.conf"].Secrets, by["passwd"].Secrets, by["MANIFEST.txt"].Secrets)
	}
	v, err := s.ViewFile("/etc/wpa_supplicant.conf", false)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(v.Lines, "\n")
	if strings.Contains(all, "correct horse") || !strings.Contains(all, "psk=\"••••") || !strings.Contains(all, "ssid=\"home-wifi\"") || !strings.Contains(all, "key_mgmt=WPA-PSK") || v.Hidden != 1 || !v.Text {
		t.Errorf("masked view (hidden %d):\n%s", v.Hidden, all)
	}
	v, _ = s.ViewFile("/etc/wpa_supplicant.conf", true)
	if !strings.Contains(strings.Join(v.Lines, "\n"), "correct horse battery") || v.Hidden != 0 {
		t.Error("reveal must show the value")
	}
	v, _ = s.ViewFile("/etc/passwd", false)
	if strings.Contains(strings.Join(v.Lines, "\n"), "ZZZZ") || !strings.Contains(v.Lines[0], "root:x:0") {
		t.Errorf("passwd: %v", v.Lines)
	}
	v, _ = s.ViewFile("/etc/blob.bin", false)
	if v.Text || len(v.Lines) != 1 || !strings.Contains(v.Lines[0], "00 01 02 03") {
		t.Errorf("binary view: %+v", v)
	}
	if _, err := s.ViewFile("/etc", false); err == nil {
		t.Error("a folder is not viewable")
	}
	if s.Version() != "2.3.1" || s.Files() < 5 || !strings.HasPrefix(s.Info(), "squashfs 4.0") {
		t.Errorf("version %q files %d info %q", s.Version(), s.Files(), s.Info())
	}
	if got := b.Firmware(); got != "Akam 2.3.1" {
		t.Errorf("firmware %q", got)
	}
}

func TestFirmwareStockAndUnknown(t *testing.T) {
	if got := appBackup(t, false).Firmware(); got != "stock" {
		t.Errorf("no manifest: %q", got)
	}
	dir := filepath.Join(t.TempDir(), "20261128")
	mk(t, dir, Layout2K, nil, true)
	b, _ := Read(dir)
	if got := b.Firmware(); got != "unknown" {
		t.Errorf("raw app: %q", got)
	}
}

func TestViewControlCharactersAreDefused(t *testing.T) {
	if got := visible("a\x1b[2Jb\tc"); strings.ContainsRune(got, 0x1b) || !strings.Contains(got, "a·[2Jb") {
		t.Errorf("visible: %q", got)
	}
}

func TestExtractIsSafe(t *testing.T) {
	b := appBackup(t, false)
	app, _ := b.AppPartition()
	s, err := OpenSquash(b.Dir, app)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dest := t.TempDir()
	out, n, err := s.Extract("/etc/passwd", dest)
	if err != nil || n != 1 || filepath.Base(out) != "passwd" {
		t.Fatalf("extract: %q %d %v", out, n, err)
	}
	if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	// a second extraction never replaces the first
	out2, _, err := s.Extract("/etc/passwd", dest)
	if err != nil || out2 == out || filepath.Base(out2) != "passwd-2" {
		t.Errorf("second: %q %v", out2, err)
	}
	// a folder, links skipped, Windows device names skipped
	if _, n, err = s.Extract("/etc", dest); err != nil || n < 4 {
		t.Errorf("folder: %d %v", n, err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "etc", "resolv.conf")); err == nil {
		t.Error("a link was extracted")
	}
	if _, err := os.Lstat(filepath.Join(dest, "etc", "nul.txt")); err == nil {
		t.Error("a Windows device name was extracted")
	}
	if _, _, err := s.Extract("/etc/passwd", filepath.Join(dest, "missing")); err == nil {
		t.Error("extract into a missing folder")
	}
	if _, _, err := s.Extract("/nope", dest); err == nil {
		t.Error("extract of a missing file")
	}
	// nothing was written in the backup folder
	if _, err := os.Stat(filepath.Join(b.Dir, "passwd")); err == nil {
		t.Error("wrote in the backup")
	}
}

func TestExportPartition(t *testing.T) {
	b := appBackup(t, false)
	dest := t.TempDir()
	p := b.Partitions[3]
	out, err := ExportPartition(b, p, dest)
	if err != nil || filepath.Base(out) != "mtd3.bin" {
		t.Fatalf("export: %q %v", out, err)
	}
	src, _ := os.ReadFile(filepath.Join(b.Dir, "mtd3.bin"))
	got, _ := os.ReadFile(out)
	if string(src) != string(got) {
		t.Error("the export differs from the partition")
	}
	if out2, _ := ExportPartition(b, p, dest); filepath.Base(out2) != "mtd3-2.bin" {
		t.Errorf("never replace: %q", out2)
	}
	if _, err := ExportPartition(b, Partition{File: "mtd9.bin"}, dest); err == nil {
		t.Error("missing partition")
	}
}

func TestMaskLine(t *testing.T) {
	for _, c := range []struct {
		file, in string
		hidden   bool
	}{
		{"/etc/x.conf", "psk=secretvalue", true},
		{"/etc/x.conf", "  password = hunter2", true},
		{"/etc/x.conf", `"api_key": "abcdef"`, true},
		{"/etc/x.conf", "key_mgmt=WPA-PSK", false},
		{"/etc/x.conf", "ssid=home", false},
		{"/etc/x.conf", "# password=old", false},
		{"/etc/x.conf", "password=", false},
		{"/etc/shadow", "root:$6$abc$def:19000:0:99999:7:::", true},
		{"/etc/shadow", "daemon:*:19000:0:99999:7:::", false},
	} {
		got, hid := MaskLine(c.file, c.in)
		if hid != c.hidden || (hid && strings.Contains(got, "hunter2")) {
			t.Errorf("MaskLine(%q) = %q, %v", c.in, got, hid)
		}
	}
}
