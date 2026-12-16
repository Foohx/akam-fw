package kit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
)

func TestMinFirmwareIsAVersion(t *testing.T) {
	if _, ok := kit.ParseVersion(kit.MinFirmware); !ok || strings.HasPrefix(kit.MinFirmware, "v") {
		t.Fatalf("MinFirmware %q is not X.Y.Z", kit.MinFirmware)
	}
}

func TestMinFirmwareIsNotNewerThanTheRepoFirmware(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "release", "firmware_version"))
	if err != nil {
		t.Skip("skip: not in a source checkout")
	}
	cur := strings.TrimSpace(string(b))
	if c, ok := kit.CompareVersions(kit.MinFirmware, cur); !ok || c > 0 {
		t.Errorf("MinFirmware %s is newer than the firmware of this tree (%q)", kit.MinFirmware, cur)
	}
}

func TestListingIgnoresFirmwareOlderThanMin(t *testing.T) {
	data := list(
		rel("firmware-v0.0.9", false, false, full("0.0.9")...),
		rel("firmware-v0.1.0", false, false, full("0.1.0")...),
		rel("firmware-v0.2.0", false, false, full("0.2.0")...),
	)
	got, err := kit.ParseReleases(data, false, model)
	if err != nil {
		t.Fatal(err)
	}
	if v := versions(got); v != "0.2.0 0.1.0" {
		t.Errorf("listing %q: an older-than-minimum release is offered, or a good one lost", v)
	}
	old := list(rel("firmware-v0.0.9", false, false, full("0.0.9")...))
	if got, _ = kit.ParseReleases(old, false, model); len(got) != 0 {
		t.Errorf("only an old release: %q", versions(got))
	}
}

func TestExplicitOlderFirmwareIsRefused(t *testing.T) {
	if err := kit.CheckFirmwareVersion("0.0.9"); err == nil || !strings.Contains(err.Error(), "older than the oldest") {
		t.Errorf("0.0.9: %v", err)
	}
	for _, v := range []string{kit.MinFirmware, "0.1.1", "1.0.0"} {
		if err := kit.CheckFirmwareVersion(v); err != nil {
			t.Errorf("%s refused: %v", v, err)
		}
	}
}
