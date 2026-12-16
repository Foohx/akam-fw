package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
)

// mk makes a backup folder with sparse partition files of the right sizes, each starting with head[i].
func mk(t *testing.T, dir string, l Layout, heads map[int]string, sums bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var sizes []int64
	var pat string
	if l == Layout2K {
		pat = "mtd%d.bin"
		for _, s := range appfs.Layout() {
			sizes = append(sizes, int64(s))
		}
	} else {
		pat = "mtdblock%d.bin"
		sizes = sizes1080
	}
	var sl strings.Builder
	for i, sz := range sizes {
		p := filepath.Join(dir, fmt.Sprintf(pat, i))
		if err := os.WriteFile(p, []byte(heads[i]), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, sz); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		h := sha256.Sum256(b)
		fmt.Fprintf(&sl, "%s  %s\n", hex.EncodeToString(h[:]), filepath.Base(p))
	}
	if sums {
		if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sl.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// resum rewrites SHA256SUMS for the partition files that are there.
func resum(t *testing.T, dir string) {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var sl strings.Builder
	for _, e := range es {
		if strings.HasSuffix(e.Name(), ".bin") {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			h := sha256.Sum256(b)
			fmt.Fprintf(&sl, "%s  %s\n", hex.EncodeToString(h[:]), e.Name())
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sl.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScanLayoutsDatesAndOrder(t *testing.T) {
	root := t.TempDir()
	cam := filepath.Join(root, "Akam backups", "salon")
	mk(t, filepath.Join(cam, "20261114"), Layout2K, map[int]string{3: "hsqs", 4: "\x85\x19xx"}, true)
	mk(t, filepath.Join(cam, "20261128"), Layout2K, map[int]string{3: "hsqs"}, true)
	mk(t, filepath.Join(cam, "20261128-2"), Layout2K, nil, false)
	if err := os.WriteFile(filepath.Join(cam, "20261128", "camera_info.txt"),
		[]byte("camera: 192.0.2.5\nmodel=rot2k\nkind=akam\nsource=ssh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cam, "not-a-backup"), 0o700); err != nil {
		t.Fatal(err)
	}
	mk(t, filepath.Join(root, "Akam backups", "garage", "2026-10-02"), Layout1080, map[int]string{7: "hsqs"}, true)

	bs := Scan(root, "salon")
	if len(bs) != 3 {
		t.Fatalf("got %d backups", len(bs))
	}
	if filepath.Base(bs[0].Dir) != "20261128-2" || filepath.Base(bs[1].Dir) != "20261128" || filepath.Base(bs[2].Dir) != "20261114" {
		t.Errorf("order: %s %s %s", bs[0].Dir, bs[1].Dir, bs[2].Dir)
	}
	b := bs[1]
	if b.Layout != Layout2K || b.Model != "rot2k" || b.Kind != "akam" || b.Source != "ssh" || !b.FromAkam() {
		t.Errorf("info: %+v", b)
	}
	if !b.Date.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)) || b.Camera != "salon" {
		t.Errorf("date/camera: %v %q", b.Date, b.Camera)
	}
	if b.Partitions[3].Type != "squashfs" || b.Partitions[3].Name != "appfs" || b.Partitions[0].Type != "empty" {
		t.Errorf("types: %+v", b.Partitions)
	}
	if bs[2].Partitions[4].Type != "jffs2" {
		t.Errorf("jffs2: %+v", bs[2].Partitions[4])
	}
	if b.Integrity != Unchecked || b.Size <= 0 {
		t.Errorf("integrity/size: %v %d", b.Integrity, b.Size)
	}
	g := Scan(root, "garage")
	if len(g) != 1 || g[0].Layout != Layout1080 || len(g[0].Partitions) != 8 || g[0].Partitions[7].Name != "app" ||
		!g[0].Date.Equal(time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("1080p: %+v", g)
	}
	if got := Cameras(root); len(got) != 2 || got[0] != "garage" || got[1] != "salon" {
		t.Errorf("cameras = %v", got)
	}
	if all := scanAll(root); len(all) != 4 || all[0].Camera != "salon" {
		t.Errorf("all = %d", len(all))
	}
	if l := Scan(root, "salon"); len(l) == 0 || filepath.Base(l[0].Dir) != "20261128-2" {
		t.Errorf("newest = %v", l)
	}
	if got := Scan(root, "nobody"); len(got) != 0 {
		t.Errorf("scan of nobody = %v", got)
	}
	if got := b.Age(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)); got != 12*24*time.Hour+12*time.Hour {
		t.Errorf("age = %v", got)
	}
	if b.Age(b.Date.Add(-time.Hour)) != 0 {
		t.Error("future age must be 0")
	}
}

func TestTopAcceptsTheFolderItself(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "salon", "20261114"), Layout2K, nil, true)
	if len(Scan(root, "salon")) != 1 {
		t.Error("a root that is already the Akam backups folder must work")
	}
	if len(Scan(root, "default")) != 0 || len(Scan(filepath.Join(root, "missing"), "salon")) != 0 {
		t.Error("missing folders are empty lists")
	}
}

func TestVerify(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "20261114")
	mk(t, dir, Layout2K, map[int]string{3: "hsqs"}, true)
	b, ok := Read(dir)
	if !ok {
		t.Fatal("not read")
	}
	if err := Verify(ctx, &b); err != nil || b.Integrity != OK || len(b.Problems) != 0 || b.Partitions[3].SHA256 == "" {
		t.Fatalf("ok: %v %v %v", err, b.Integrity, b.Problems)
	}
	// a flipped byte
	p := filepath.Join(dir, "mtd2.bin")
	f, _ := os.OpenFile(p, os.O_WRONLY, 0)
	_, _ = f.WriteAt([]byte{1}, 10)
	f.Close()
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != Failed || len(b.Problems) != 1 || !strings.Contains(b.Problems[0], "mtd2.bin") {
		t.Errorf("failed: %v %v", b.Integrity, b.Problems)
	}
	// no sums
	os.Remove(filepath.Join(dir, "SHA256SUMS"))
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != NoSums {
		t.Errorf("no sums: %v", b.Integrity)
	}
	// a garbled SHA256SUMS is a failure, not a pass
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte("garbage\n"), 0o600)
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != Failed {
		t.Errorf("garbled: %v", b.Integrity)
	}
	// a sums file listing a partition with ../ is refused
	os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(strings.Repeat("a", 64)+"  ../x\n"), 0o600)
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != Failed {
		t.Errorf("escape: %v", b.Integrity)
	}
	// a partition missing, and a short one
	mk(t, dir, Layout2K, nil, true)
	os.Remove(filepath.Join(dir, "mtd5.bin"))
	os.Truncate(filepath.Join(dir, "mtd4.bin"), 100)
	resum(t, dir)
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != Incomplete || len(b.Problems) < 2 {
		t.Errorf("incomplete: %v %v", b.Integrity, b.Problems)
	}
	// a partition absent from SHA256SUMS
	mk(t, dir, Layout2K, nil, true)
	sp := filepath.Join(dir, "SHA256SUMS")
	data, _ := os.ReadFile(sp)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	os.WriteFile(sp, []byte(strings.Join(lines[:5], "\n")+"\n"), 0o600)
	b, _ = Read(dir)
	if Verify(ctx, &b); b.Integrity != Incomplete {
		t.Errorf("unlisted: %v %v", b.Integrity, b.Problems)
	}
}

func TestVerifyCancelled(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261114")
	mk(t, dir, Layout2K, nil, true)
	b, _ := Read(dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Verify(ctx, &b); err == nil {
		t.Error("a cancelled verify must say so")
	}
}

func TestMixedAndEmptyFolders(t *testing.T) {
	d := t.TempDir()
	if _, ok := Read(d); ok {
		t.Error("an empty folder is not a backup")
	}
	os.WriteFile(filepath.Join(d, "mtd0.bin"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(d, "mtdblock0.bin"), []byte("x"), 0o600)
	b, ok := Read(d)
	if !ok || b.Layout != LayoutNone || len(b.Partitions) != 0 {
		t.Errorf("mixed: %+v", b)
	}
}

func TestSymlinksAreNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root := t.TempDir()
	cam := filepath.Join(root, "Akam backups", "salon")
	real := filepath.Join(t.TempDir(), "elsewhere")
	mk(t, real, Layout2K, nil, true)
	os.MkdirAll(cam, 0o700)
	if err := os.Symlink(real, filepath.Join(cam, "20261114")); err != nil {
		t.Fatal(err)
	}
	if got := Scan(root, "salon"); len(got) != 0 {
		t.Errorf("a linked folder was followed: %v", got)
	}
	// a linked partition file is not counted
	dir := filepath.Join(cam, "20261115")
	mk(t, dir, Layout2K, nil, true)
	os.Remove(filepath.Join(dir, "mtd0.bin"))
	os.Symlink(filepath.Join(real, "mtd0.bin"), filepath.Join(dir, "mtd0.bin"))
	b, _ := Read(dir)
	if b.Partitions[0].Present {
		t.Error("a linked partition must count as missing")
	}
}

func TestInfoIsSanitised(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261114")
	mk(t, dir, Layout2K, nil, true)
	os.WriteFile(filepath.Join(dir, "camera_info.txt"), []byte("model=a\x1b[2Jb\nkind="+strings.Repeat("z", 200)+"\n"), 0o600)
	b, _ := Read(dir)
	if strings.ContainsRune(b.Model, 0x1b) || len(b.Kind) > 64 {
		t.Errorf("not sanitised: %q %q", b.Model, b.Kind)
	}
}

func TestTypeOf(t *testing.T) {
	for _, c := range []struct {
		head string
		size int64
		want string
	}{
		{"hsqs", 9, "squashfs"}, {"\x19\x85ab", 9, "jffs2"}, {"\x27\x05\x19\x56", 9, "uimage"},
		{"\xd0\x0d\xfe\xed", 9, "dtb"}, {"\x1f\x8bxx", 9, "gzip"}, {"\xfd7zXZ\x00", 9, "xz"},
		{"\xff\xff\xff\xff", 9, "empty"}, {"\x00\x00\x00\x00", 9, "empty"}, {"", 0, "empty"}, {"abcd", 9, "raw"},
		{"hs", 9, "raw"},
	} {
		if got := TypeOf([]byte(c.head), c.size); got != c.want {
			t.Errorf("TypeOf(%q) = %s, want %s", c.head, got, c.want)
		}
	}
}

// Scanning and verifying never write in a backup folder.
func TestReadOnly(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Akam backups", "salon", "20261114")
	mk(t, dir, Layout2K, map[int]string{3: "hsqs"}, true)
	snap := func() string {
		var sb strings.Builder
		filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
			fmt.Fprintf(&sb, "%s %d %v\n", p, fi.Size(), fi.ModTime().UnixNano())
			return nil
		})
		return sb.String()
	}
	before := snap()
	for _, b := range Scan(root, "salon") {
		Verify(context.Background(), &b)
	}
	scanAll(root)
	if snap() != before {
		t.Error("the backup folder changed")
	}
}
