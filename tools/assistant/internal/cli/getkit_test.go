package cli_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
	"github.com/Foohx/akam-fw/tools/assistant/internal/kit/kittest"
)

// kitServer serves a built kit over HTTPS (a test certificate) and records the requested paths.
type kitServer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	hits []string
}

func newKitServer(t *testing.T, b kittest.Built) *kitServer {
	t.Helper()
	ks := &kitServer{}
	ks.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ks.mu.Lock()
		ks.hits = append(ks.hits, r.URL.Path)
		ks.mu.Unlock()
		name := filepath.Base(r.URL.Path)
		if !strings.HasPrefix(r.URL.Path, "/firmware-v1.0.0/") {
			http.NotFound(w, r)
			return
		}
		data, err := os.ReadFile(filepath.Join(b.Dir, name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(ks.srv.Close)
	return ks
}

func getKitEnv(t *testing.T, ks *kitServer, _ *kittest.Built) *env {
	t.Helper()
	e := newEnv(t)
	e.writeState("step_doctor_done=2026-11-11T00:00:00Z\n")
	if ks != nil {
		e.http = kittest.ClientFor(ks.srv)
		t.Setenv("AKAM_KIT_URL_BASE", ks.srv.URL)
	}
	return e
}

func TestGetKitDownloadsAndVerifiesAKit(t *testing.T) {
	b := kittest.Build(t, t.TempDir(), kittest.Spec{})
	ks := newKitServer(t, b)
	e := getKitEnv(t, ks, &b)
	r := e.run("", "get-kit", "--version", "1.0.0")
	expectRC(t, r, 0)
	contains(t, r.out, "Step 2/9 - Get the Akam kit",
		"Downloading the lsc-indoor-1080p-ak3918 kit 1.0.0 from "+ks.srv.URL+"/firmware-v1.0.0 (HTTPS only; nothing from it is run before it is verified).",
		"ok: akam-kit-lsc-indoor-1080p-ak3918-1.0.0.tar.xz sha256 "+b.TarSHA+" matches SHA256SUMS",
		"ok: archive layout is safe", "ok: kit_format 2 is supported", "MANIFEST entries match (akam_version 1.0.0",
		"Kit verified (format 2, sha256 "+b.TarSHA[:12]+"...).",
		"Tip: compare that sha256 with the one in the release notes, or pass --expect-sha256 HEX.")
	if e.readState("mode") != "kit" || e.readState("kit_sha") != b.TarSHA || e.readState("kit_dir_ok") != "0" || e.readState("kit_version") != "1.0.0" || e.readState("kit_format") != "2" {
		t.Errorf("state: mode=%q sha=%q dir_ok=%q version=%q format=%q", e.readState("mode"), e.readState("kit_sha"), e.readState("kit_dir_ok"), e.readState("kit_version"), e.readState("kit_format"))
	}
	if e.readState("step_get_kit_done") == "" {
		t.Error("step not marked done")
	}
	for _, f := range []string{"bin/flash_tool", "scripts/flash/akam_reflash_ssh.sh", "MANIFEST.txt"} {
		if _, err := os.Stat(filepath.Join(e.state, "kit", f)); err != nil {
			t.Errorf("kit not extracted: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.state, "downloads", "1.0.0", "SHA256SUMS")); err != nil {
		t.Error("SHA256SUMS not kept")
	}
	if got := strings.Join(ks.hits, " "); got != "/firmware-v1.0.0/akam-kit-lsc-indoor-1080p-ak3918-1.0.0.tar.xz /firmware-v1.0.0/SHA256SUMS" {
		t.Errorf("requests: %s", got)
	}
	// the state it leaves is a valid get-kit step
	r = e.run("", "status")
	contains(t, r.out, "2. [done   ] get-kit")
	// a second run replaces the extracted tree
	expectRC(t, e.run("", "get-kit", "--version", "v1.0.0", "--expect-sha256", b.TarSHA[:12]), 0)
}

// A kit whose file differs from its line in SHA256SUMS (modified, or cut short in the download) is refused,
// nothing is extracted and the step is not marked done.
func TestGetKitRefusesAModifiedOrTruncatedKit(t *testing.T) {
	for name, mod := range map[string]func([]byte) []byte{
		"modified":  func(d []byte) []byte { d[len(d)/2] ^= 0xff; return d },
		"truncated": func(d []byte) []byte { return d[:len(d)-5] },
	} {
		t.Run(name, func(t *testing.T) {
			b := kittest.Build(t, t.TempDir(), kittest.Spec{})
			data, _ := os.ReadFile(b.Tarball)
			if err := os.WriteFile(b.Tarball, mod(data), 0o644); err != nil {
				t.Fatal(err)
			}
			e := getKitEnv(t, newKitServer(t, b), nil)
			r := e.run("", "get-kit", "--version", "1.0.0")
			expectRC(t, r, 1)
			contains(t, r.err+r.out, "verify_kit: FAIL: sha256 mismatch for akam-kit-lsc-indoor-1080p-ak3918-1.0.0.tar.xz",
				"the kit failed verification (see the message above).")
			if e.readState("step_get_kit_done") != "" {
				t.Error("marked done")
			}
			if _, err := os.Stat(filepath.Join(e.state, "kit")); err == nil {
				t.Error("an unverified kit was extracted")
			}
		})
	}
}

// A kit without a SHA256SUMS in its release, or not listed in it, is refused: there is no unchecked mode for a
// tarball and nothing to confirm.
func TestGetKitRefusesAKitWithoutItsChecksum(t *testing.T) {
	b := kittest.Build(t, t.TempDir(), kittest.Spec{})
	if err := os.Remove(filepath.Join(b.Dir, "SHA256SUMS")); err != nil {
		t.Fatal(err)
	}
	e := getKitEnv(t, newKitServer(t, b), nil)
	r := e.run("", "get-kit", "--version", "1.0.0")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "firmware release 1.0.0 was not found, or it has no kit for LSC Smart Indoor 1080p (lsc-indoor-1080p-ak3918) (SHA256SUMS).")
	if e.readState("step_get_kit_done") != "" {
		t.Error("marked done")
	}
	// SHA256SUMS that does not list the kit
	b = kittest.Build(t, t.TempDir(), kittest.Spec{})
	if err := os.WriteFile(filepath.Join(b.Dir, "SHA256SUMS"), []byte(strings.Repeat("0", 64)+"  other.tar.xz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e = getKitEnv(t, newKitServer(t, b), nil)
	r = e.run("", "get-kit", "--version", "1.0.0")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "is not listed in")
}

// A firmware older than the oldest this assistant supports is refused before any download.
func TestGetKitRefusesAFirmwareOlderThanMinFirmware(t *testing.T) {
	e := getKitEnv(t, nil, nil)
	r := e.run("", "get-kit", "--version", "0.0.1")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "firmware 0.0.1 is older than the oldest this assistant supports ("+kit.MinFirmware+")")
}

func TestGetKitRefusals(t *testing.T) {
	b := kittest.Build(t, t.TempDir(), kittest.Spec{})
	t.Run("release not found", func(t *testing.T) {
		ks := newKitServer(t, b)
		e := getKitEnv(t, ks, &b)
		r := e.run("", "get-kit", "--version", "9.9.9")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "firmware release 9.9.9 was not found, or it has no kit for LSC Smart Indoor 1080p (lsc-indoor-1080p-ak3918) (akam-kit-lsc-indoor-1080p-ak3918-9.9.9.tar.xz).")
	})
	t.Run("tampered download", func(t *testing.T) {
		bad := kittest.Build(t, t.TempDir(), kittest.Spec{BadSumsLine: true})
		e := getKitEnv(t, newKitServer(t, bad), &bad)
		r := e.run("", "get-kit", "--version", "1.0.0")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "sha256 mismatch for akam-kit-lsc-indoor-1080p-ak3918-1.0.0.tar.xz", "do not use it.")
	})
	t.Run("expected sha256 differs", func(t *testing.T) {
		e := getKitEnv(t, newKitServer(t, b), &b)
		r := e.run("", "get-kit", "--version", "1.0.0", "--expect-sha256", "deadbeefdead")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "does not start with --expect-sha256")
	})
	t.Run("plain http is never used", func(t *testing.T) {
		e := getKitEnv(t, nil, &b)
		t.Setenv("AKAM_KIT_URL_BASE", "http://127.0.0.1:1")
		r := e.run("", "get-kit", "--version", "1.0.0")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "refusing a non-HTTPS download address")
	})
	t.Run("redirect to http is refused", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/evil", http.StatusFound)
		}))
		defer srv.Close()
		e := getKitEnv(t, nil, &b)
		e.http = kittest.ClientFor(srv)
		t.Setenv("AKAM_KIT_URL_BASE", srv.URL)
		r := e.run("", "get-kit", "--version", "1.0.0")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "refusing a redirect to a non-HTTPS address")
	})
	t.Run("bad version", func(t *testing.T) {
		e := getKitEnv(t, nil, &b)
		r := e.run("", "get-kit", "--version", "1/../2")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "'1/../2' is not a valid version.")
	})
	t.Run("no --version and no list to ask", func(t *testing.T) {
		e := getKitEnv(t, nil, &b)
		r := e.runVersion("1.0.0-dev", "get-kit")
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "cannot tell which firmware release to download", "pass --version X.Y.Z", "--kit FILE for a kit you already have")
	})
	t.Run("blocked before doctor", func(t *testing.T) {
		e := newEnv(t)
		r := e.run("", "get-kit", "--kit", b.Tarball)
		expectRC(t, r, 1)
		contains(t, r.out+r.err, "step 'get-kit' needs these steps first: doctor")
	})
}

func TestGetKitFromAFile(t *testing.T) {
	b := kittest.Build(t, t.TempDir(), kittest.Spec{})
	e := getKitEnv(t, nil, &b)
	r := e.run("", "get-kit", "--kit", b.Tarball)
	expectRC(t, r, 0)
	if e.readState("kit_path") != b.Tarball {
		t.Errorf("kit_path %q", e.readState("kit_path"))
	}
	r = e.run("", "get-kit", "--kit", filepath.Join(b.Dir, "missing.tar.xz"))
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "kit not found: ", "check the path given to --kit.")
	// a folder is not checked against any SHA256SUMS: it needs --allow-dir
	folder := filepath.Join(t.TempDir(), "kitcopy")
	if err := kit.CopyTree(filepath.Join(e.state, "kit"), folder); err != nil {
		t.Fatal(err)
	}
	r = e.run("", "get-kit", "--kit", folder)
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "the kit is a folder, which is not checked against any SHA256SUMS.")
	r = e.run("", "get-kit", "--kit", folder, "--allow-dir")
	expectRC(t, r, 0)
	contains(t, r.err+r.out, "directory mode: the folder is not checked against any SHA256SUMS")
	if e.readState("kit_dir_ok") != "1" {
		t.Error("a folder kit must be recorded as accepted by --allow-dir")
	}
}

func TestGetKitDryRun(t *testing.T) {
	b := kittest.Build(t, t.TempDir(), kittest.Spec{})
	ks := newKitServer(t, b)
	e := getKitEnv(t, ks, &b)
	e.writeState("")
	if err := os.WriteFile(filepath.Join(e.state, "state.dry"), []byte("step_doctor_done=2026-11-11T00:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := e.run("", "--dry-run", "get-kit", "--version", "1.0.0")
	expectRC(t, r, 0)
	contains(t, r.out, "REHEARSAL (--dry-run)", "WOULD download "+ks.srv.URL+"/firmware-v1.0.0/akam-kit-lsc-indoor-1080p-ak3918-1.0.0.tar.xz", "WOULD verify ")
	if len(ks.hits) != 0 {
		t.Errorf("a dry run downloaded: %v", ks.hits)
	}
	r = e.runVersion("1.0.0-dev", "--dry-run", "get-kit")
	expectRC(t, r, 0)
	contains(t, r.out, "(rehearsal: using the placeholder version X.Y.Z)")
}
