package cli_test

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testfake"
)

// Import of an API key made before 0.1.0 (api-key import FILE): checked against the camera first, then kept like
// a key this assistant made. The secret is never printed or logged.

func (e *env) keyFileOf(name, content string) string {
	e.t.Helper()
	p := filepath.Join(e.t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil { // the user's own file is often 0644: import must still work
		e.t.Fatal(err)
	}
	return p
}

func (e *env) oldKey() akamapi.Key {
	e.t.Helper()
	e.noAPIKey()
	k, err := e.cam.NewAPIKey("scripts", "admin")
	if err != nil {
		e.t.Fatal(err)
	}
	return k
}

func keyText(k akamapi.Key) string { return k.ID + ":" + hex.EncodeToString(k.Secret) + "\n" }

func (e *env) storedKey() (string, bool) {
	b, err := os.ReadFile(filepath.Join(e.state, "api_key"))
	return string(b), err == nil
}

func TestKeyImportAcceptedAfterTheCameraAcceptsIt(t *testing.T) {
	e := newEnv(t)
	k := e.oldKey()
	f := e.keyFileOf("old_key", keyText(k))
	r := e.run("", "api-key", "import", f)
	expectRC(t, r, 0)
	contains(t, r.out, "accepted by the camera", "saved in")
	if got, ok := e.storedKey(); !ok || got != keyText(k) {
		t.Fatalf("stored key %q", got)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(e.state, "api_key"))
		if st.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", st.Mode().Perm())
		}
	}
	// the imported key works for a settings command (the camera has no other key)
	r2 := e.run("", "api-key", "status")
	expectRC(t, r2, 0)
	secret := hex.EncodeToString(k.Secret)
	for _, o := range []string{r.out, r.err, r2.out, r2.err, e.logText(), strings.Join(e.cam.Commands(), "\n")} {
		if strings.Contains(o, secret) {
			t.Fatal("the secret appears in an output, the log or a command")
		}
	}
	// the one call made to check it is signed and read only
	for _, q := range e.cam.APIRequests() {
		if q.Method != "GET" {
			t.Errorf("import sent %s %s", q.Method, q.Path)
		}
	}
}

func TestKeyImportRefusedWhenTheCameraRejectsIt(t *testing.T) {
	e := newEnv(t)
	e.noAPIKey()
	if _, err := e.cam.NewAPIKey("other", "admin"); err != nil { // the API listens, with another key
		t.Fatal(err)
	}
	other := akamapi.Key{ID: "0badc0de", Secret: make([]byte, 32)}
	other.Secret[0] = 7
	f := e.keyFileOf("wrong", keyText(other))
	r := e.run("", "api-key", "import", f)
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "the camera refused this key", "It was not stored")
	if _, ok := e.storedKey(); ok {
		t.Fatal("a rejected key was stored")
	}
	secret := hex.EncodeToString(other.Secret)
	for _, o := range []string{r.out, r.err, e.logText(), strings.Join(e.cam.Commands(), "\n")} {
		if strings.Contains(o, secret) {
			t.Fatal("the secret appears in an output, the log or a command")
		}
	}
}

func TestKeyImportNotStoredWhenTheAPIIsClosed(t *testing.T) {
	e := newEnv(t)
	k := e.oldKey()
	f := e.keyFileOf("k", keyText(k))
	e.cam.RevokeAPIKeys() // nothing listens
	r := e.run("", "api-key", "import", f)
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "cannot be checked, so it was not stored")
	if _, ok := e.storedKey(); ok {
		t.Fatal("an unchecked key was stored")
	}
}

func TestKeyImportBadFormatRefused(t *testing.T) {
	good := "0badc0de:" + strings.Repeat("ab", 32)
	for name, content := range map[string]string{
		"empty": "", "no colon": strings.Repeat("ab", 36), "short id": "0bad:" + strings.Repeat("ab", 32),
		"short secret": "0badc0de:abcd", "upper case": strings.ToUpper(good), "garbage": "SECRETSECRETSECRET\n",
		"too large": good + strings.Repeat("\n", 5000),
	} {
		e := newEnv(t)
		e.noAPIKey()
		f := e.keyFileOf("k", content)
		r := e.run("", "api-key", "import", f)
		if r.rc == 0 {
			t.Errorf("%s: accepted", name)
		}
		if _, ok := e.storedKey(); ok {
			t.Errorf("%s: stored", name)
		}
		if n := len(e.cam.APIRequests()); n != 0 {
			t.Errorf("%s: the camera was asked %d times about an invalid key", name, n)
		}
		notContains(t, r.out+r.err+e.logText(), strings.Repeat("ab", 32), "SECRETSECRET")
	}
	e := newEnv(t)
	r := e.run("", "api-key", "import", filepath.Join(t.TempDir(), "missing"))
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "cannot read the key file")
	r = e.run("", "api-key", "import")
	expectRC(t, r, 2)
}

func TestKeyImportDoesNotReplaceWithoutAnswer(t *testing.T) {
	e := newEnv(t) // this PC has a key
	before, _ := e.storedKey()
	e.cam.RevokeAPIKeys()
	k, _ := e.cam.NewAPIKey("scripts", "admin")
	f := e.keyFileOf("k", keyText(k))
	r := e.run("n\n", "api-key", "import", f)
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "already has an API key", "not confirmed")
	if got, _ := e.storedKey(); got != before {
		t.Fatal("the kept key changed")
	}
	r = e.run("y\n", "api-key", "import", f)
	expectRC(t, r, 0)
	if got, _ := e.storedKey(); got != keyText(k) {
		t.Fatal("the key was not replaced after yes")
	}
}

func TestKeyImportDryRunTouchesNothing(t *testing.T) {
	e := newEnv(t)
	e.noAPIKey()
	r := e.run("", "--dry-run", "api-key", "import", "whatever")
	expectRC(t, r, 0)
	contains(t, r.out, "WOULD read the key", "GET /info")
	if _, ok := e.storedKey(); ok || len(e.cam.Commands()) != 0 || len(e.cam.APIRequests()) != 0 {
		t.Fatal("a rehearsal touched something")
	}
}

// The "No API key" messages point to the import.
func TestNoKeyMessagesPointToTheImport(t *testing.T) {
	e := newEnv(t)
	e.noAPIKey()
	t.Setenv("AKAM_FORCE_TTY", "")
	r := e.run("", "led")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "api-key import FILE")
}

// Installation older than 0.1.0 on a 1080p: read only detection by the program name, said once, with what to do.
func TestUpdateSaysInstallationOlderThan010(t *testing.T) {
	for name, opt := range map[string]func(*testfake.Options){
		"ak_rtsp": func(o *testfake.Options) { o.LegacyNames = true },
		"camyn":   func(o *testfake.Options) { o.OldCamynName = true },
	} {
		w := newFlashWorld(t, testfake.FlashOptions{}, opt)
		r := w.update("n\n")
		all := r.out + r.err
		contains(t, all, "Installation older than 0.1.0 detected", "ak_rtsp or camyn", "bash wizard", "api-key import FILE", "Updating an installation older than 0.1.0")
		if strings.Count(all, "Installation older than 0.1.0 detected") != 1 {
			t.Errorf("%s: said more than once", name)
		}
		w.checkClosedSet(t)
		w.unchanged(t)
	}
	w := newFlashWorld(t, testfake.FlashOptions{})
	r := w.update("n\n")
	notContains(t, r.out+r.err, "older than 0.1.0")
}

// On a 2K both words reach the import (api-key is key-2k there).
func TestKeyImportReachableOn2K(t *testing.T) {
	for _, cmd := range []string{"api-key", "key-2k"} {
		e := newEnv(t)
		r := e.run("", "--model", rotModel, "--dry-run", cmd, "import", "FILE")
		expectRC(t, r, 0)
		contains(t, r.out, "Import an existing API key", "WOULD read the key")
	}
}

func keySecretOf(e *env) string {
	b, _ := e.storedKey()
	return strings.TrimSpace(b[strings.Index(b, ":")+1:])
}

func TestKeyShowAsksFirstAndShowsOnStdoutOnly(t *testing.T) {
	e := newEnv(t)
	secret := keySecretOf(e)
	if len(secret) != 64 {
		t.Fatalf("no key: %q", secret)
	}
	r := e.run("y\n", "api-key", "show")
	expectRC(t, r, 0)
	contains(t, r.err, "Show it? [y/N]")
	contains(t, r.out, "On screen only", "API key secret: "+secret)
	notContains(t, r.err, secret)
	notContains(t, e.logText(), secret)
	filepath.Walk(e.state, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && fi.Name() != "api_key" {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				t.Errorf("the secret is in %s", p)
			}
		}
		return nil
	})
}

func TestKeyShowRefusedWithoutAYes(t *testing.T) {
	e := newEnv(t)
	secret := keySecretOf(e)
	for _, in := range []string{"", "\n", "n\n", "maybe\n"} {
		r := e.run(in, "api-key", "show")
		notContains(t, r.out+r.err, secret)
		contains(t, r.out+r.err, "Nothing was shown")
	}
	t.Setenv("AKAM_FORCE_TTY", "")
	r := e.run("y\n", "api-key", "show")
	expectRC(t, r, 1)
	notContains(t, r.out+r.err, secret)
	contains(t, r.out+r.err, "needs a terminal")
	r = e.run("", "api-key", "show", "--yes")
	expectRC(t, r, 0)
	contains(t, r.out, secret)
	notContains(t, e.logText(), secret)
}

func TestKeyShowWithoutAKeyPointsToTheImport(t *testing.T) {
	e := newEnv(t)
	e.noAPIKey()
	r := e.run("y\n", "api-key", "show")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "no API key for this camera", "api-key import FILE")
}
