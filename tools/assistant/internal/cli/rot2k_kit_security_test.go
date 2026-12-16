package cli_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit/kittest"
)

// SEC1: a kit that is DOWNLOADED is used only when its line in the SHA256SUMS of the same release matches. A release
// without SHA256SUMS, or whose SHA256SUMS does not match the kit (a modified or truncated file), is refused: there
// is no unchecked mode and no question to answer yes to.
func TestDownloaded2KKitWithoutAMatchingChecksumIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		sums string // "": the release has no SHA256SUMS
		want string
	}{
		"no SHA256SUMS":  {"", "was not found, or it has no kit"},
		"another digest": {strings.Repeat("0", 64) + "  akam-kit-" + rotModel + "-1.0.0.tar.xz\n", "sha256 mismatch"},
		"kit not listed": {strings.Repeat("0", 64) + "  other.tar.xz\n", "is not listed in"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "SHA256SUMS") {
					if c.sums == "" {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write([]byte(c.sums))
					return
				}
				_, _ = w.Write([]byte("not a kit, and it must never be opened"))
			}))
			t.Cleanup(srv.Close)
			e := newEnv(t)
			e.http = kittest.ClientFor(srv)
			t.Setenv("AKAM_KIT_URL_BASE", srv.URL)
			e.writeState("camera_model=" + rotModel + "\ncamera_ip=192.0.2.10\n")
			_, bdir := appfsDirs(t)
			// every question is answered yes: the refusal must not depend on a refused question
			r := e.run("yes\nyes\nyes\nyes\n", "--model", rotModel, "update", "--backup-dir", bdir, "--version", "1.0.0")
			if r.rc == 0 {
				t.Fatalf("a downloaded kit without a matching checksum was accepted:\n%s%s", r.out, r.err)
			}
			contains(t, r.out+r.err, c.want)
			notContains(t, r.out+r.err, "What will change")
		})
	}
}
