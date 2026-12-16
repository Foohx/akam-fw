package backups

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func world(t *testing.T) (from, to string) {
	t.Helper()
	from, to = t.TempDir(), t.TempDir()
	mk(t, filepath.Join(from, "Akam backups", "salon", "20261114"), Layout2K, map[int]string{3: "hsqs"}, true)
	mk(t, filepath.Join(from, "Akam backups", "salon", "20261128"), Layout2K, nil, true)
	mk(t, filepath.Join(from, "Akam backups", "garage", "20261002"), Layout1080, nil, true)
	return from, to
}

func TestPlanCountsEverything(t *testing.T) {
	from, to := world(t)
	p, err := PlanMigration(from, to)
	if err != nil || len(p.Items) != 3 || p.Cameras != 2 || p.Bytes <= 0 {
		t.Fatalf("plan: %+v %v", p, err)
	}
	if _, err := PlanMigration(from, filepath.Join(from, "Akam backups", "salon")); err == nil {
		t.Error("a destination inside the source must be refused")
	}
	if _, err := PlanMigration(filepath.Join(to, "deeper"), to); err != nil {
		t.Errorf("sibling folders: %v", err)
	}
	if _, err := PlanMigration(from, from); err == nil {
		t.Error("the same folder must be refused")
	}
}

func TestCopyVerifiesAndLeavesTheSourceAlone(t *testing.T) {
	from, to := world(t)
	p, _ := PlanMigration(from, to)
	before := tree(t, from)
	var last, total int64
	copied, err := p.Run(context.Background(), func(d, tot int64) { last, total = d, tot })
	if err != nil || len(copied) != 3 {
		t.Fatalf("run: %v %v", copied, err)
	}
	if last != total || total != p.Bytes {
		t.Errorf("progress %d of %d (plan %d)", last, total, p.Bytes)
	}
	if tree(t, from) != before {
		t.Error("the source changed")
	}
	if _, err := os.Stat(filepath.Join(p.ToTop, Marker)); err == nil {
		t.Error("the marker stays after a complete copy")
	}
	for _, c := range copied {
		b, ok := Read(c.To)
		if !ok {
			t.Fatalf("%s is not a backup", c.To)
		}
		if err := Verify(context.Background(), &b); err != nil || b.Integrity != OK {
			t.Errorf("%s: %v %v", c.To, err, b.Integrity)
		}
		if fi, _ := os.Stat(filepath.Join(c.To, "mtd0.bin")); fi != nil && fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
	// running again after an interruption keeps what is there
	again, err := p.Run(context.Background(), nil)
	if err != nil || len(again) != 3 || again[0].To != copied[0].To {
		t.Errorf("rerun: %v %v", again, err)
	}
}

func tree(t *testing.T, dir string) string {
	t.Helper()
	var sb strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			sb.WriteString(p + " " + string(rune(fi.Size()%251+'a')) + "\n")
		}
		return nil
	})
	return sb.String()
}

// An interrupted copy leaves no half backup in the new folder and does not touch the source.
func TestCancelledCopyLeavesNoHalfBackup(t *testing.T) {
	from, to := world(t)
	p, _ := PlanMigration(from, to)
	before := tree(t, from)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := p.Run(ctx, func(d, tot int64) {
		if calls++; calls == 3 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("a cancelled copy must say so")
	}
	if tree(t, from) != before {
		t.Error("the source changed")
	}
	for _, b := range scanAll(to) {
		if v := (&b); Verify(context.Background(), v) == nil && v.Integrity != OK {
			t.Errorf("a half backup was left: %s (%v)", b.Dir, v.Integrity)
		}
	}
	if _, err := os.Stat(filepath.Join(p.ToTop, Marker)); err != nil {
		t.Error("the marker must stay after an interruption")
	}
	// and the run can be completed afterwards
	if copied, err := p.Run(context.Background(), nil); err != nil || len(copied) != 3 {
		t.Errorf("resume: %v %v", copied, err)
	}
}

// A name already taken by a different backup keeps both.
func TestCopyKeepsADifferentBackupWithTheSameName(t *testing.T) {
	from, to := world(t)
	mk(t, filepath.Join(to, "Akam backups", "salon", "20261128"), Layout2K, map[int]string{0: "different"}, true)
	p, _ := PlanMigration(from, to)
	copied, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range copied {
		if strings.HasSuffix(c.To, "20261128-2") {
			found = true
		}
	}
	if !found {
		t.Errorf("copied: %v", copied)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "Akam backups", "salon", "20261128", "mtd0.bin")); !strings.HasPrefix(string(b), "different") {
		t.Error("the backup that was already there was replaced")
	}
}

func TestRemoveSourcesNeedsAMatchingCopy(t *testing.T) {
	from, to := world(t)
	p, _ := PlanMigration(from, to)
	copied, _ := p.Run(context.Background(), nil)
	// someone changes a copy: nothing is deleted at that point
	f, _ := os.OpenFile(filepath.Join(copied[1].To, "mtd0.bin"), os.O_WRONLY, 0)
	f.WriteAt([]byte("x"), 5)
	f.Close()
	n, err := RemoveSources(copied)
	if err == nil {
		t.Fatal("a copy that no longer matches must stop the deletion")
	}
	if n != 1 {
		t.Errorf("removed %d before the mismatch", n)
	}
	if _, err := os.Stat(copied[1].From); err != nil {
		t.Error("the source whose copy differs was deleted")
	}
	// a clean one: files and empty folders go, an unrelated file keeps its folder
	from, to = world(t)
	p, _ = PlanMigration(from, to)
	copied, _ = p.Run(context.Background(), nil)
	os.WriteFile(filepath.Join(copied[0].From, "notes.txt"), []byte("mine"), 0o600)
	n, err = RemoveSources(copied)
	if err != nil || n != 3 {
		t.Fatalf("remove: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(copied[0].From, "notes.txt")); err != nil {
		t.Error("an unrelated file was deleted")
	}
	if _, err := os.Stat(filepath.Join(copied[0].From, "mtd0.bin")); err == nil {
		t.Error("the backup file is still there")
	}
}

func TestMigrationRefusesAnAliasOfTheSource(t *testing.T) {
	from, _ := world(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(from, alias); err != nil {
		t.Skip("no symlinks")
	}
	if _, err := PlanMigration(from, alias); err == nil {
		t.Error("a link to the current folder must be refused")
	}
	// a link inside the destination chain that leads back into the source
	if _, err := PlanMigration(from, filepath.Join(alias, "Akam backups")); err == nil {
		t.Error("a link into the source must be refused")
	}
}

func TestRemoveSourcesRefusesAnAliasCopy(t *testing.T) {
	from, _ := world(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Join(from, "Akam backups"), alias); err != nil {
		t.Skip("no symlinks")
	}
	src := filepath.Join(from, "Akam backups", "salon", "20261114")
	// the "copy" is the very same folder reached through a link
	n, err := RemoveSources([]Copied{{From: src, To: filepath.Join(alias, "salon", "20261114")}})
	if err == nil || n != 0 {
		t.Fatalf("an alias must stop the deletion: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(src, "mtd0.bin")); err != nil {
		t.Error("the only copy was deleted")
	}
	// a copy that is a hard link of the source is the same file
	dst := filepath.Join(t.TempDir(), "20261114")
	os.Mkdir(dst, 0o700)
	es, _ := os.ReadDir(src)
	for _, e := range es {
		if err := os.Link(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			t.Skip("no hard links")
		}
	}
	if n, err := RemoveSources([]Copied{{From: src, To: dst}}); err == nil || n != 0 {
		t.Fatalf("a hard link is not a copy: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(src, "mtd0.bin")); err != nil {
		t.Error("the only copy was deleted")
	}
}
