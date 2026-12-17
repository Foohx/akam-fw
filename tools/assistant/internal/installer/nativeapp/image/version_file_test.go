package image

import (
	"strings"
	"testing"
)

// local/akam/VERSION is what the camera reports as its firmware version; it must be the kit's akam_version, exactly
// as akamd's reader (src/core/version/release_version.c) accepts it.
func TestVersionFile(t *testing.T) {
	for _, v := range []string{"0.2.0", "0.2.0-dev", "test1", "40922c3-dirty", "1.2.3+b_4", strings.Repeat("a", 63)} {
		b, err := versionFile(v)
		if err != nil || string(b) != v+"\n" {
			t.Errorf("%q: %q, %v", v, b, err)
		}
	}
	for _, v := range []string{"", "0.2 0", "0.2.0\n", "a/b", `0"1`, "<1>", "é", strings.Repeat("a", 64)} {
		if b, err := versionFile(v); err == nil {
			t.Errorf("%q accepted: %q", v, b)
		}
	}
}

func TestImageCarriesTheVersionFile(t *testing.T) {
	r, _, _ := buildFixture(t, "app_fake")
	for _, e := range r.Listing {
		if e.Path == "/local/akam/VERSION" {
			if e.Size != int64(len("test1\n")) || e.Mode&0o777 != 0o644 {
				t.Fatalf("VERSION: %+v", e)
			}
			return
		}
	}
	t.Fatal("no /local/akam/VERSION in the image (the fixture kit says akam_version=test1)")
}
