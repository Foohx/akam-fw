package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/cli"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testfake"
)

// `akam wifi add|list|remove` against the fake camera, which runs the REAL tools/flash_scripts/akam_wifi.sh (the embedded
// copy, sent to its RAM) in its fake root: prompts, validation, stdin-only secrets, the file, the dead-man.

const (
	wifiNewPass = "N3w-r0uter-pass!"
	wifiOldPass = "old-router-pass"
)

func wifiRoot(e *env) string {
	return filepath.Join(e.cam.Root, "etc", "config", "wpa_supplicant.conf")
}

func (e *env) wifiSeed() {
	e.t.Helper()
	conf := "ctrl_interface=/var/run/wpa_supplicant\nupdate_config=1\nnetwork={\n    ssid=\"OldNet\"\n    psk=\"" + wifiOldPass + "\"\n    key_mgmt=WPA-PSK\n}\n"
	if err := os.WriteFile(wifiRoot(e), []byte(conf), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) wifiConf() string {
	b, _ := os.ReadFile(wifiRoot(e))
	return string(b)
}

func fastWifi(t *testing.T) {
	t.Helper()
	t.Cleanup(cli.SetWifiTimings(50*time.Millisecond, 50*time.Millisecond))
}

func wifiEnv(t *testing.T, cur string) *env {
	t.Helper()
	fastWifi(t)
	e := newEnv(t, func(o *testfake.Options) { o.WifiCurrent = cur })
	e.wifiSeed()
	return e
}

func (e *env) noLeak(r result, secrets ...string) {
	e.t.Helper()
	for _, s := range secrets {
		if strings.Contains(r.out+r.err, s) || strings.Contains(e.logText(), s) {
			e.t.Errorf("%q leaked into the output or the log", s)
		}
		for _, c := range e.cam.Commands() {
			if strings.Contains(c, s) {
				e.t.Errorf("%q is in a command line: %q", s, c)
			}
		}
		filepath.Walk(e.state, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && !strings.HasSuffix(p, ".secrets") {
				if b, _ := os.ReadFile(p); strings.Contains(string(b), s) {
					e.t.Errorf("%q is in %s", s, p)
				}
			}
			return nil
		})
	}
}

func TestWifiAddKeepsTheOldNetworkAndAsksNoPasswordInArgv(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	r := e.run(wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add", "--ssid", "Maison 2")
	expectRC(t, r, 0)
	contains(t, r.out, "keeps its current network", "Maison 2 was added")
	conf := e.wifiConf()
	if strings.Count(conf, "network={") != 2 || !strings.Contains(conf, `ssid="OldNet"`) || !strings.Contains(conf, wifiOldPass) {
		t.Errorf("the old network is not kept:\n%s", conf)
	}
	psk, _ := cli.WifiPSK(wifiNewPass, "Maison 2")
	if !strings.Contains(conf, "\n    psk="+psk+"\n") || !strings.Contains(conf, "ssid=4d6169736f6e2032") || strings.Contains(conf, wifiNewPass) {
		t.Errorf("the new network is not there (SSID in hex, raw derived key, no clear password):\n%s", conf)
	}
	if st, _ := os.Stat(wifiRoot(e)); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	e.noLeak(r, wifiNewPass, wifiOldPass)
	if !sentToCamera(e, "sh /tmp/akam_wifi.sh add") || !sentToCamera(e, "sh /tmp/akam_wifi.sh confirm") {
		t.Errorf("commands: %v", e.cam.Commands())
	}
	if _, err := os.Stat(filepath.Join(e.cam.Root, "tmp", "akam_wifi.pend")); err == nil {
		t.Error("the change was not confirmed (dead-man still armed)")
	}
}

func TestWifiAddAsksTheName(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	r := e.run("Box-2\n"+wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add")
	expectRC(t, r, 0)
	if !strings.Contains(e.wifiConf(), "ssid="+"426f782d32") {
		t.Errorf("conf:\n%s", e.wifiConf())
	}
	e.noLeak(r, wifiNewPass)
}

func TestWifiAddRefusals(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	before := e.wifiConf()
	for name, c := range map[string]struct {
		in   string
		args []string
	}{
		"short password":       {"short\nshort\ny\n", []string{"--ssid", "X"}},
		"passwords differ":     {wifiNewPass + "\nother-pass-123\ny\n", []string{"--ssid", "X"}},
		"non ASCII password":   {"motdepasse-é-é\nmotdepasse-é-é\ny\n", []string{"--ssid", "X"}},
		"answered no":          {wifiNewPass + "\n" + wifiNewPass + "\nn\n", []string{"--ssid", "X"}},
		"empty name":           {"\n", nil},
		"control in the name":  {wifiNewPass + "\n" + wifiNewPass + "\ny\n", []string{"--ssid", "a\x01b"}},
		"name of 33 bytes":     {wifiNewPass + "\n" + wifiNewPass + "\ny\n", []string{"--ssid", strings.Repeat("a", 33)}},
		"argument not allowed": {"", []string{"--ssid", "X", "extra"}},
	} {
		n := len(e.cam.Commands())
		r := e.run(c.in, append([]string{"wifi", "add"}, c.args...)...)
		if name == "answered no" {
			expectRC(t, r, 0)
		} else if r.rc == 0 {
			t.Errorf("%s: accepted", name)
		}
		if e.wifiConf() != before {
			t.Errorf("%s: the file changed", name)
		}
		for _, cmd := range e.cam.Commands()[n:] {
			if strings.Contains(cmd, "akam_wifi.sh add") {
				t.Errorf("%s: sent an add: %v", name, cmd)
			}
		}
		e.noLeak(r, wifiNewPass)
	}
}

func TestWifiAddPasswordFile(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	f := filepath.Join(e.home, "pw")
	os.WriteFile(f, []byte(wifiNewPass+"\n"), 0o644)
	os.Chmod(f, 0o644)
	r := e.run("y\n", "wifi", "add", "--ssid", "NewNet", "--password-file", f)
	if r.rc == 0 || strings.Count(e.wifiConf(), "network={") != 1 {
		t.Errorf("a world-readable password file must be refused: rc=%d\n%s", r.rc, e.wifiConf())
	}
	os.Chmod(f, 0o600)
	r = e.run("y\n", "wifi", "add", "--ssid", "NewNet", "--password-file", f)
	expectRC(t, r, 0)
	if psk, _ := cli.WifiPSK(wifiNewPass, "NewNet"); !strings.Contains(e.wifiConf(), "psk="+psk) || strings.Contains(e.wifiConf(), wifiNewPass) {
		t.Errorf("conf:\n%s", e.wifiConf())
	}
	e.noLeak(r, wifiNewPass)
	// a link, a directory: refused
	link := filepath.Join(e.home, "pwlink")
	os.Symlink(f, link)
	if r := e.run("y\n", "wifi", "add", "--ssid", "ViaLink", "--password-file", link); r.rc == 0 || strings.Contains(e.wifiConf(), "ViaLink") {
		t.Error("a symbolic link as password file must be refused")
	}
	if r := e.run("y\n", "wifi", "add", "--ssid", "ViaDir", "--password-file", e.home); r.rc == 0 {
		t.Error("a directory as password file must be refused")
	}
	// --yes answers the question, no terminal prompt is needed for the password
	r = e.run("", "wifi", "add", "--ssid", "Third-net", "--password-file", f, "--yes")
	expectRC(t, r, 0)
	if strings.Count(e.wifiConf(), "network={") != 3 {
		t.Errorf("conf:\n%s", e.wifiConf())
	}
}

func TestWifiUpdateKnownNetwork(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	r := e.run("brand-new-pass-1\nbrand-new-pass-1\ny\n", "wifi", "add", "--ssid", "OldNet")
	expectRC(t, r, 0)
	contains(t, r.out, "already saved", "was changed")
	conf := e.wifiConf()
	if psk, _ := cli.WifiPSK("brand-new-pass-1", "OldNet"); strings.Count(conf, "network={") != 1 || strings.Contains(conf, wifiOldPass) || !strings.Contains(conf, "psk="+psk) || strings.Contains(conf, "brand-new-pass-1") {
		t.Errorf("conf:\n%s", conf)
	}
}

func TestWifiList(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	r := e.run("", "wifi", "list")
	expectRC(t, r, 0)
	contains(t, r.out, "OldNet   (connected)")
	e.run(wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add", "--ssid", "Maison 2")
	r = e.run("", "wifi", "list")
	expectRC(t, r, 0)
	contains(t, r.out, "OldNet   (connected)", "    Maison 2")
	e.noLeak(r, wifiNewPass, wifiOldPass)
	os.Remove(wifiRoot(e))
	r = e.run("", "wifi", "list")
	if r.rc == 0 {
		t.Error("no file: must fail")
	}
}

func TestWifiRemove(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	e.run(wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add", "--ssid", "NewNet")
	// the network in use: refused, even with a yes
	r := e.run("y\n", "wifi", "remove", "OldNet")
	if r.rc == 0 || strings.Count(e.wifiConf(), "network={") != 2 {
		t.Errorf("the network in use must be refused: rc=%d", r.rc)
	}
	contains(t, r.err+r.out, "network the camera uses now", "--force")
	// unknown name
	r = e.run("y\n", "wifi", "remove", "Nope")
	if r.rc == 0 {
		t.Error("unknown name accepted")
	}
	// --force while another is known
	r = e.run("y\n", "wifi", "remove", "OldNet", "--force")
	expectRC(t, r, 0)
	conf := e.wifiConf()
	if strings.Count(conf, "network={") != 1 || strings.Contains(conf, "OldNet") {
		t.Errorf("conf:\n%s", conf)
	}
	// the last network never goes, force or not
	r = e.run("y\n", "wifi", "remove", "NewNet", "--force")
	if r.rc == 0 || strings.Count(e.wifiConf(), "network={") != 1 {
		t.Errorf("the last network must stay: rc=%d", r.rc)
	}
	contains(t, r.err+r.out, "only network")
	// a name answered "no" is not removed
	e2 := wifiEnv(t, "OldNet")
	e2.run(wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add", "--ssid", "NewNet")
	r = e2.run("n\n", "wifi", "remove", "NewNet")
	expectRC(t, r, 0)
	if strings.Count(e2.wifiConf(), "network={") != 2 {
		t.Error("removed after a no")
	}
	r = e2.run("y\n", "wifi", "remove", "NewNet")
	expectRC(t, r, 0)
	if strings.Count(e2.wifiConf(), "network={") != 1 {
		t.Error("not removed")
	}
}

func TestWifiRemoveWhenTheCameraCannotTellItsNetwork(t *testing.T) {
	e := wifiEnv(t, "?")
	e.run(wifiNewPass+"\n"+wifiNewPass+"\ny\n", "wifi", "add", "--ssid", "NewNet")
	r := e.run("y\n", "wifi", "remove", "NewNet")
	if r.rc == 0 || strings.Count(e.wifiConf(), "network={") != 2 {
		t.Errorf("without knowing the network in use, remove needs --force: rc=%d", r.rc)
	}
	contains(t, r.err+r.out, "cannot tell which network it uses", "--force is safe")
	r = e.run("", "wifi", "list")
	contains(t, r.out, "could not say which network it uses (it has no iwconfig or iw")
	r = e.run("y\n", "wifi", "remove", "NewNet", "--force")
	expectRC(t, r, 0)
}

// A change the camera cannot confirm (here: its window ends before this computer asks) is undone by the camera itself.
func TestWifiDeadManRevertsAnUnconfirmedChange(t *testing.T) {
	t.Cleanup(cli.SetWifiTimings(2500*time.Millisecond, 100*time.Millisecond))
	e := newEnv(t, func(o *testfake.Options) { o.WifiCurrent = "OldNet"; o.WifiDeadman = 1 })
	e.wifiSeed()
	before := e.wifiConf()
	r := e.run("brand-new-pass-1\nbrand-new-pass-1\ny\n", "wifi", "add", "--ssid", "OldNet")
	if r.rc == 0 {
		t.Errorf("a reverted change must not be reported as done:\n%s%s", r.out, r.err)
	}
	if e.wifiConf() != before {
		t.Errorf("the old file did not come back:\n%s", e.wifiConf())
	}
	e.noLeak(r, "brand-new-pass-1")
}

func TestWifiOnA2KUsesTheSameSSHPath(t *testing.T) {
	fastWifi(t)
	e := newEnv(t, func(o *testfake.Options) { o.WifiCurrent = "OldNet" })
	e.with2K(nil)
	e.wifiSeed()
	r := e.run("", "wifi", "list")
	expectRC(t, r, 0)
	contains(t, r.out, "OldNet   (connected)")
}

func TestWifiDryRunTouchesNothing(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	n := len(e.cam.Commands())
	for _, args := range [][]string{{"wifi", "add"}, {"wifi", "list"}, {"wifi", "remove", "OldNet"}} {
		r := e.run("", append([]string{"--dry-run"}, args...)...)
		expectRC(t, r, 0)
		contains(t, r.out, "WOULD")
	}
	if len(e.cam.Commands()) != n {
		t.Errorf("the dry run reached the camera: %v", e.cam.Commands()[n:])
	}
}

func TestWifiUsage(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	for _, args := range [][]string{{"wifi", "remove"}, {"wifi", "list", "x"}, {"wifi", "remove", "a", "b"}} {
		if r := e.run("", args...); r.rc == 0 {
			t.Errorf("%v accepted", args)
		}
	}
}

// The Network screen of the camera page: Wi-Fi > list, and Wi-Fi > add (the same flow as the command).
func TestWifiFromTheNetworkScreen(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	e.needHelpers()
	e.rememberCamera("salon", "127.0.0.1")
	r := e.run("3\n5\n4\n2\n8\n10\n", "--camera", "salon") // options > network > Wi-Fi > list
	expectRC(t, r, 0)
	contains(t, r.out, "Wi-Fi networks saved on the camera", "OldNet   (connected)")
	r = e.run("3\n5\n4\n1\nNetScreen\n"+wifiNewPass+"\n"+wifiNewPass+"\ny\n8\n10\n", "--camera", "salon") // options > network > Wi-Fi > add
	expectRC(t, r, 0)
	if psk, _ := cli.WifiPSK(wifiNewPass, "NetScreen"); !strings.Contains(e.wifiConf(), "psk="+psk) || strings.Count(e.wifiConf(), "network={") != 2 {
		t.Errorf("conf:\n%s", e.wifiConf())
	}
	e.noLeak(r, wifiNewPass)
}

// IEEE 802.11i-2004 annex H.4 test vectors (the first two; the third one was cross-checked with another PBKDF2 implementation), plus a 64-digit raw key kept as it is.
func TestWifiPSKVectors(t *testing.T) {
	for _, c := range []struct{ pass, ssid, want string }{
		{"password", "IEEE", "f42c6fc52df0ebef9ebb4b90b38a5f902e83fe1b135a70e23aed762e9710a12e"},
		{"ThisIsAPassword", "ThisIsASSID", "0dc0d6eb90555ed6419756b9a15ec3e3209b63df707dd508d14581f8982721af"},
		{strings.Repeat("a", 63), strings.Repeat("Z", 32), "2d43d0dabfdd635377172efa1fc4b4b87dbfc4219193909ded9a7cfb89a3097b"},
	} {
		got, err := cli.WifiPSK(c.pass, c.ssid)
		if err != nil || got != c.want {
			t.Errorf("PSK(%q,%q) = %q, %v; want %s", c.pass, c.ssid, got, err, c.want)
		}
	}
	raw := strings.Repeat("AB", 32)
	if got, _ := cli.WifiPSK(raw, "x"); got != strings.ToLower(raw) {
		t.Errorf("a 64-digit key must go as it is: %s", got)
	}
}

// A passphrase with a quote and a '#' (which wpa_supplicant would cut at) never reaches the file: only the derived key does.
func TestWifiPassphraseWithQuoteAndHashIsNeverWritten(t *testing.T) {
	e := wifiEnv(t, "OldNet")
	const pw = `abc"d#efgh`
	r := e.run(pw+"\n"+pw+"\ny\n", "wifi", "add", "--ssid", "Odd")
	expectRC(t, r, 0)
	conf := e.wifiConf()
	psk, _ := cli.WifiPSK(pw, "Odd")
	if !strings.Contains(conf, "psk="+psk+"\n") || strings.Contains(conf, "abc") || strings.Contains(conf, "#") || strings.Count(conf, `"`) != 4 {
		t.Errorf("conf:\n%s", conf)
	}
	e.noLeak(r, pw)
}
