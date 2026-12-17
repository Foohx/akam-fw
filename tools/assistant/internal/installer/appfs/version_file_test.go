package appfs

import (
	"bytes"
	"strings"
	"testing"
)

// The camera reports the content of akam/bin/VERSION as its firmware version (the assistant's downgrade gate and its
// check after an update compare it with the kit's akam_version): the image and the card must carry exactly the kit's version.
func TestImageAndCardCarryTheKitVersion(t *testing.T) {
	f := kitFiles()
	useBusyBox(t, f)
	res, err := build(t, stockAppfs(t, stockInit), f)
	if err != nil {
		t.Fatal(err)
	}
	n := find(treeOf(t, res.Image), "akam/bin/VERSION")
	if n == nil || string(n.Data) != "0.2.0\n" || n.Mode&0o777 != 0o644 {
		t.Fatalf("akam/bin/VERSION in the image: %+v", n)
	}
	if !strings.Contains(res.Manifest, "akam_version=0.2.0\n") {
		t.Errorf("the image manifest does not name the version:\n%s", res.Manifest)
	}
	c, err := BuildCard(cardKit(t), CardInput{PubKey: []byte(testPub), SSID: "home", Pass: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	for _, cf := range c.Files {
		if cf.Path == "akam/bin/VERSION" {
			got = cf.Data
		}
	}
	if string(got) != "0.2.0\n" {
		t.Errorf("akam/bin/VERSION on the card: %q", got)
	}
}

// Only the version changes between two kits: the VERSION file is the one file of the image that differs in content.
func TestVersionFileFollowsTheKitVersion(t *testing.T) {
	a, b := kitFiles(), kitFiles()
	b[pathManifest] = bytes.ReplaceAll(b[pathManifest], []byte("akam_version=0.2.0"), []byte("akam_version=0.3.1-dev"))
	useBusyBox(t, a)
	useBusyBox(t, b)
	ra, err := build(t, stockAppfs(t, stockInit), sealKit(a))
	if err != nil {
		t.Fatal(err)
	}
	rb, err := build(t, stockAppfs(t, stockInit), sealKit(b))
	if err != nil {
		t.Fatal(err)
	}
	if n := find(treeOf(t, rb.Image), "akam/bin/VERSION"); n == nil || string(n.Data) != "0.3.1-dev\n" {
		t.Fatalf("VERSION of the second image: %+v", n)
	}
	if ra.SHA256 == rb.SHA256 {
		t.Error("two kits of different versions give the same image")
	}
	for _, p := range []string{"akam/bin/akamd", "akam/busybox", "akam/own_app_run.sh"} {
		if !bytes.Equal(find(treeOf(t, ra.Image), p).Data, find(treeOf(t, rb.Image), p).Data) {
			t.Errorf("%s differs between the two images", p)
		}
	}
}

// A kit version the camera program would refuse (it would then report "unknown") never reaches an image.
func TestKitVersionTheCameraWouldRefuse(t *testing.T) {
	for name, v := range map[string]string{"empty": "", "space": "0.2 0", "quote": `0.2.0"x`, "markup": "<b>", "too long": strings.Repeat("1", 64)} {
		f := kitFiles()
		f[pathManifest] = bytes.ReplaceAll(f[pathManifest], []byte("akam_version=0.2.0"), []byte("akam_version="+v))
		useBusyBox(t, f)
		if _, err := build(t, stockAppfs(t, stockInit), sealKit(f)); err == nil || !strings.Contains(err.Error(), "akam_version") {
			t.Errorf("%s: err %v", name, err)
		}
	}
	f := kitFiles()
	f[pathManifest] = bytes.ReplaceAll(f[pathManifest], []byte("akam_version=0.2.0"), []byte("akam_version="+strings.Repeat("1", 63)))
	useBusyBox(t, f)
	if _, err := build(t, stockAppfs(t, stockInit), sealKit(f)); err != nil {
		t.Errorf("63 bytes: %v", err)
	}
}

// The camera now reports exactly the text of its VERSION file, which is the kit's akam_version. The checks of the update
// (downgrade gate before, version seen after the reboot) are run with these values.
func TestUpdateVersionChecksWithTheReportedVersion(t *testing.T) {
	t.Run("the camera reports exactly the kit version after the reboot: no warning", func(t *testing.T) {
		u := newUWorld(t)
		u.detect = Camera{Version: "0.3.0"}
		res, err := RunUpdate(u.prepare(t), u.deps())
		if err != nil || !res.Verified || res.VersionSeen != "0.3.0" || res.Note != "" {
			t.Fatalf("%v %+v", err, res)
		}
	})
	t.Run("the camera still reports the old release: warned, the image is still checked", func(t *testing.T) {
		u := newUWorld(t)
		u.detect = Camera{Version: "0.2.0"}
		res, err := RunUpdate(u.prepare(t), u.deps())
		if err != nil || !res.Verified || !strings.Contains(res.Note, `reports version "0.2.0", the kit says "0.3.0"`) {
			t.Fatalf("%v %+v", err, res)
		}
	})
	t.Run("a camera that reports unknown after the reboot is a mismatch, not a version", func(t *testing.T) {
		u := newUWorld(t)
		u.detect = Camera{Version: "unknown"}
		res, err := RunUpdate(u.prepare(t), u.deps())
		if err != nil || !res.Verified || !strings.Contains(res.Note, `"unknown"`) {
			t.Fatalf("%v %+v", err, res)
		}
	})
	t.Run("a dev kit version is compared as text", func(t *testing.T) {
		u := newUWorld(t)
		u.kit = kitVersion(t, "0.3.0-dev")
		u.in.Kit = u.kit
		u.detect = Camera{Version: "0.3.0-dev"}
		res, err := RunUpdate(u.prepare(t), u.deps())
		if err != nil || !res.Verified || res.Note != "" {
			t.Fatalf("%v %+v", err, res)
		}
	})
	t.Run("downgrade gate: an older kit than the reported release is refused", func(t *testing.T) {
		u := newUWorld(t)
		u.in.Camera.Version = "0.3.0"
		u.in.Kit = kitVersion(t, "0.1.0")
		if _, err := PrepareUpdate(u.in); err == nil || !strings.Contains(err.Error(), "older") {
			t.Fatal(err)
		}
	})
	t.Run("downgrade gate: a camera that reports no version falls back to the recorded one", func(t *testing.T) {
		u := newUWorld(t) // the recorded current image is 0.2.0
		u.in.Camera.Version = ""
		u.in.Kit = kitVersion(t, "0.1.0")
		if _, err := PrepareUpdate(u.in); err == nil || !strings.Contains(err.Error(), "older") {
			t.Fatal(err)
		}
		u.in.Kit = kitVersion(t, "0.3.0")
		if p, err := PrepareUpdate(u.in); err != nil || p.FromVersion != "0.2.0" {
			t.Fatalf("%v %+v", err, p)
		}
	})
}
