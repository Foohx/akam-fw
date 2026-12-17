package appfs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/squashfs"
)

// legacyImage is an appfs as the first scripts made it: /akam/akam_flash_boot.sh and bin/akam2k_rtsp (no akamd).
func legacyImage(t *testing.T, prog string, withBoot bool) []byte {
	t.Helper()
	ak := squashfs.NewDir("akam", 0o755)
	if withBoot {
		ak.Add(squashfs.NewFile("akam_flash_boot.sh", 0o755, []byte("#!/bin/sh\n:\n")))
	}
	root := squashfs.NewDir("", 0o755).Add(ak,
		squashfs.NewDir("bin", 0o755).Add(squashfs.NewFile(prog, 0o755, elf("legacy"))))
	sq, _, err := squashfs.Build(root, squashfs.Options{BlockSize: 131072, Time: fixtureTime, AllTime: true, XattrsAllowed: true})
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, PartitionSize)
	copy(img, sq)
	return img
}

// a pre-0.1.0 world: the camera runs a legacy image, the store has no record
func newPreWorld(t *testing.T, prog string) (*uworld, []byte) {
	t.Helper()
	u := newUWorld(t)
	leg := legacyImage(t, prog, true)
	u.cam.mtd[3] = append([]byte(nil), leg...)
	u.store = ImageStore{Dir: filepath.Join(t.TempDir(), "images")}
	u.in.Store = u.store
	u.in.Camera.Version = ""
	return u, leg
}

func adoptCam(c *fakeCam) func(int) (Conn, error) { return func(int) (Conn, error) { return c, nil } }

func TestAdoptLegacyThenUpdateRehearses(t *testing.T) {
	for _, prog := range []string{"akam2k_rtsp", "ak_rtsp"} {
		t.Run(prog, func(t *testing.T) {
			u, leg := newPreWorld(t, prog)
			if _, err := PrepareUpdate(u.in); err == nil || !strings.Contains(err.Error(), "no record") {
				t.Fatalf("an unknown image was accepted: %v", err)
			}
			ad, err := Adopt(context.Background(), adoptCam(u.cam), u.backup[3], nil)
			if err != nil {
				t.Fatal(err)
			}
			if !ad.Legacy || ad.SHA != sum(leg) || !bytes.Equal(ad.Image, leg) {
				t.Fatalf("%+v", ad)
			}
			if n := u.cam.count("dd if=/dev/mtd3"); n != 2 {
				t.Fatalf("mtd3 read %d times, want 2", n)
			}
			for _, c := range u.cam.cmds {
				if !strings.HasPrefix(c, "dd if=/dev/mtd3") && c != "cat /proc/mtd" {
					t.Fatalf("adopting sent %q: it must only read", c)
				}
			}
			if err := u.store.SetCurrent(ad.Image, ImageMeta{SHA256: ad.SHA}); err != nil {
				t.Fatal(err)
			}
			// the update proceeds: it starts from the recorded image and runs its own gates (a fresh dump equal to it)
			p := u.prepare(t)
			if p.CurrentSHA != sum(leg) {
				t.Fatal("the recorded image is not the current one")
			}
			if _, err := RunUpdate(p, u.deps()); err != nil {
				t.Fatal(err)
			}
			if got := u.cam.count("dd if=/dev/mtd3"); got < 3 {
				t.Errorf("the write gates did not dump mtd3 again (%d reads)", got)
			}
			if len(u.asked) < 3 || u.asked[0] != "rehearsal" || u.asked[1] != "recovery" || !strings.HasPrefix(u.asked[2], "write:") {
				t.Errorf("asks: %v", u.asked)
			}
		})
	}
}

func TestAdoptRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("two reads differ", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		c := &flipCam{fakeCam: u.cam}
		if _, err := Adopt(ctx, func(int) (Conn, error) { return c, nil }, u.backup[3], nil); err == nil || !strings.Contains(err.Error(), "differ") {
			t.Fatal(err)
		}
	})
	t.Run("stock appfs", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		u.cam.mtd[3] = append([]byte(nil), u.backup[3]...)
		if _, err := Adopt(ctx, adoptCam(u.cam), u.backup[3], nil); !errors.Is(err, ErrStockAppfs) {
			t.Fatal(err)
		}
	})
	t.Run("stock appfs without the boot script even with no backup", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		u.cam.mtd[3] = append([]byte(nil), u.backup[3]...)
		if _, err := Adopt(ctx, adoptCam(u.cam), nil, nil); err == nil || !strings.Contains(err.Error(), "akam_flash_boot.sh") {
			t.Fatal(err)
		}
	})
	t.Run("not a squashfs", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		u.cam.mtd[3] = bytes.Repeat([]byte{0xff}, PartitionSize)
		if _, err := Adopt(ctx, adoptCam(u.cam), u.backup[3], nil); err == nil || !strings.Contains(err.Error(), "not a squashfs") {
			t.Fatal(err)
		}
	})
	t.Run("wrong size", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		u.cam.mtd[3] = u.cam.mtd[3][:PartitionSize-1]
		if _, err := Adopt(ctx, adoptCam(u.cam), u.backup[3], nil); err == nil || !strings.Contains(err.Error(), "bytes") {
			t.Fatal(err)
		}
	})
	t.Run("no camera program", func(t *testing.T) {
		if _, err := InspectImage(legacyImage(t, "other", true), nil); err == nil || !strings.Contains(err.Error(), "no camera program") {
			t.Fatal(err)
		}
	})
	t.Run("nothing is recorded by a refusal", func(t *testing.T) {
		u, _ := newPreWorld(t, "akam2k_rtsp")
		u.cam.mtd[3] = append([]byte(nil), u.backup[3]...)
		_, _ = Adopt(ctx, adoptCam(u.cam), u.backup[3], nil)
		if _, _, err := u.store.Load("current"); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("a refused image was recorded")
		}
		if u.cam.count("flashcp") != 0 || u.cam.count("cat >") != 0 {
			t.Fatal("a write was sent")
		}
	})
}

// flipCam changes the first byte of the second read of mtd3.
type flipCam struct {
	*fakeCam
	n int
}

func (f *flipCam) Run(ctx context.Context, cmd string, in io.Reader) (camssh.Result, error) {
	r, err := f.fakeCam.Run(ctx, cmd, in)
	if strings.HasPrefix(cmd, "dd if=/dev/mtd3") {
		f.n++
		if f.n == 2 {
			r.Stdout = append([]byte(nil), r.Stdout...)
			r.Stdout[0] ^= 0xff
		}
	}
	return r, err
}

func TestFindKnownImage(t *testing.T) {
	leg := legacyImage(t, "akam2k_rtsp", true)
	other := legacyImage(t, "ak_rtsp", true)
	root := t.TempDir()
	sub := filepath.Join(root, "akam-rot2k-flashed-images")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(sub, "appfs-flashed-other.squashfs"), other, 0o600)
	_ = os.WriteFile(filepath.Join(sub, "short.squashfs"), leg[:100], 0o600)
	if got := FindKnownImage(sum(leg), []string{"", filepath.Join(root, "missing"), sub}); got != "" {
		t.Fatalf("found %q for an image that is not there", got)
	}
	want := filepath.Join(sub, "appfs-flashed-20261127a.squashfs")
	_ = os.WriteFile(want, leg, 0o600)
	if got := FindKnownImage(sum(leg), []string{root}); got != want { // one level below the folder given
		t.Fatalf("got %q want %q", got, want)
	}
	if got := FindKnownImage(sum(leg), []string{sub}); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestIsLegacyImage(t *testing.T) {
	if !IsLegacyImage(legacyImage(t, "akam2k_rtsp", true)) || !IsLegacyImage(legacyImage(t, "ak_rtsp", true)) {
		t.Fatal("legacy names not detected")
	}
	u := newUWorld(t)
	if IsLegacyImage(u.old) {
		t.Fatal("an akamd image was taken for an old one")
	}
	if IsLegacyImage(legacyImage(t, "akam2k_rtsp", false)) {
		t.Fatal("a squashfs without the Akam boot script was taken for Akam")
	}
}
