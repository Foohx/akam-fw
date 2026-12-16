package cli_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/cli"
)

const rot2kID = "lsc-rotatable-2k-ak3918av130"

// fakeCam is the signed API of a 2K, in memory.
type fakeCam struct {
	mu       sync.Mutex
	settings map[string]string
	state    map[string]string
	patches  []map[string]string
	actions  []string
	args     []map[string]string
	refuse   string // a key the camera refuses
	noVel    bool
}

func (f *fakeCam) State(context.Context) (map[string]string, error) { return f.state, nil }
func (f *fakeCam) Settings(context.Context) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.settings {
		out[k] = v
	}
	return out, nil
}
func (f *fakeCam) Patch(_ context.Context, kv map[string]string) (akamapi.PatchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res := akamapi.PatchResult{Status: 200, Results: map[string]akamapi.KeyResult{}}
	for k, v := range kv {
		if k == f.refuse {
			res.Results[k] = akamapi.KeyResult{Error: "out_of_range"}
			continue
		}
		f.settings[k] = v
		res.Results[k] = akamapi.KeyResult{OK: true, Value: v}
	}
	f.patches = append(f.patches, kv)
	return res, nil
}
func (f *fakeCam) Action(_ context.Context, name string, args map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, name)
	f.args = append(f.args, args)
	if name == "ptz.vel" && f.noVel {
		return errors.New("camera answered 404 not_found")
	}
	return nil
}

func newFakeCam() *fakeCam {
	return &fakeCam{
		settings: map[string]string{"led.mode": "auto", "night.ir_led": "auto", "image.brightness": "50", "image.contrast": "50",
			"motion.enabled": "1", "motion.sensitivity": "3", "track.enabled": "1", "audio.mic_enable": "0", "mqtt.enabled": "0", "onvif.enabled": "0"},
		state: map[string]string{"sys.uptime_s": "356400", "net.wifi_rssi": "-58", "night.active": "0", "ptz.state": "home", "ptz.pan": "1200", "ptz.tilt": "340",
			"motion.active": "0", "detect.person": "1", "rtsp.clients": "2"},
	}
}

// camera2K is salon as a Rotatable 2K.
func camera2K(t *testing.T, e *env) {
	t.Helper()
	e.rememberCamera("salon", "127.0.0.1")
	p := filepath.Join(e.state, "cameras", "salon", "state")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(b, []byte("camera_model="+rot2kID+"\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func withHooks(f func(h *cli.Hooks)) func() { extraHooks = f; return func() { extraHooks = nil } }

// Left and right change the line under the cursor at once, the camera is asked with one PATCH per change,
// the change log gets one line (from Control), and a refusal changes nothing.
func TestControlQuickSettingsAreAppliedAndLogged(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	cam := newFakeCam()
	cam.refuse = "mqtt.enabled"
	defer withHooks(func(h *cli.Hooks) { h.Control = func(string) (cli.CamControl, error) { return cam, nil } })()
	ss, r := runScriptIn(t, e, "",
		keyRow{"enter", 0}, keyRow{"enter", 2}, // the camera, then Control
		keyRow{"right", 0}, // front LED auto -> on
		keyRow{"left", 2},  // brightness 50 -> 45
		keyRow{"left", 8},  // ONVIF off -> on
		keyRow{"left", 7},  // MQTT: refused by the camera
		keyRow{"left", 0},  // LED on -> auto
		keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	cam.mu.Lock()
	defer cam.mu.Unlock()
	var got []string
	for _, p := range cam.patches {
		for k, v := range p {
			got = append(got, k+"="+v)
		}
	}
	want := "led.mode=on image.brightness=45 onvif.enabled=1 mqtt.enabled=1 led.mode=auto"
	if strings.Join(got, " ") != want {
		t.Errorf("patches %v, want %s", got, want)
	}
	if cam.settings["mqtt.enabled"] != "0" {
		t.Error("a refused setting changed")
	}
	log, _ := os.ReadFile(filepath.Join(e.state, "cameras", "salon", "changes.jsonl"))
	for _, w := range []string{`"setting":"led.mode"`, `"setting":"image.brightness"`, `"where":"Control"`} {
		if !strings.Contains(string(log), w) {
			t.Errorf("change log lacks %s:\n%s", w, log)
		}
	}
	if strings.Contains(string(log), "mqtt.enabled") {
		t.Error("a refused change was logged")
	}
	frames := ss.allFrames()
	for _, w := range []string{"Control", "Front LED", "✓ applied", "up 4 d", "Wi-Fi -58 dBm", "rtsp://127.0.0.1:", "/stream0", "head pan 1200", "motion none", "person 1", "viewers 2"} {
		if !strings.Contains(frames, w) {
			t.Errorf("control screen lacks %q", w)
		}
	}
}

// A 1080p has no control screen: the row says so and opens nothing.
func TestControlNeedsA2K(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	called := false
	defer withHooks(func(h *cli.Hooks) {
		h.Control = func(string) (cli.CamControl, error) { called = true; return newFakeCam(), nil }
	})()
	ss, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if called {
		t.Error("the API was used for a camera that is not a 2K")
	}
	if !strings.Contains(ss.allFrames(), "coming soon") {
		t.Error("the row of a camera without control should say it is not available")
	}
}

// The arrows send a held velocity (slow, leased), a held key is rate limited, h goes home, and leaving
// the screen stops the head. Nothing but the arrows moves it.
func TestPTZMovesOnlyWithTheArrowsAndStopsOnExit(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	cam := newFakeCam()
	defer withHooks(func(h *cli.Hooks) { h.Control = func(string) (cli.CamControl, error) { return cam, nil } })()
	_, r := runScriptIn(t, e, "",
		keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"p", 0},
		keyRow{"right", 0}, keyRow{"right", 0}, keyRow{"right", 0}, keyRow{"right", 0}, // a held key: repeats at once
		keyRow{"x", 0}, keyRow{"j", 0}, // letters do not move the head
		keyRow{"h", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	cam.mu.Lock()
	defer cam.mu.Unlock()
	vel := 0
	for i, n := range cam.actions {
		if n == "ptz.vel" && cam.args[i]["pan"] == "0.30" && cam.args[i]["tilt"] == "0" {
			vel++
			if cam.args[i]["lease_ms"] != "450" {
				t.Errorf("lease %v", cam.args[i])
			}
		}
	}
	if vel != 1 {
		t.Errorf("%d velocity commands for 4 repeats inside the gap: %v %v", vel, cam.actions, cam.args)
	}
	if cam.actions[len(cam.actions)-1] != "ptz.vel" || cam.args[len(cam.args)-1]["pan"] != "0" {
		t.Errorf("the last command must be a stop: %v %v", cam.actions, cam.args)
	}
	home := false
	for _, n := range cam.actions {
		home = home || n == "ptz.home"
		if n == "ptz.step" || n == "ptz.move" || n == "ptz.park" {
			t.Errorf("unexpected action %s", n)
		}
	}
	if !home {
		t.Error("h did not go home")
	}
}

// A camera without ptz.vel is moved by steps.
func TestPTZFallsBackToSteps(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	cam := newFakeCam()
	cam.noVel = true
	defer withHooks(func(h *cli.Hooks) { h.Control = func(string) (cli.CamControl, error) { return cam, nil } })()
	ss, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"p", 0}, keyRow{"left", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	cam.mu.Lock()
	defer cam.mu.Unlock()
	steps := 0
	for i, n := range cam.actions {
		if n == "ptz.step" && cam.args[i]["dir"] == "left" {
			steps++
		}
	}
	if steps != 1 || !strings.Contains(ss.allFrames(), "one step per key press") {
		t.Errorf("steps %d, actions %v", steps, cam.actions)
	}
}

// Reboot needs the typed word; with it the camera is restarted over SSH and waited for.
func TestRebootNeedsTheTypedWord(t *testing.T) {
	for _, c := range []struct {
		name, typed string
		reboots     int
	}{{"wrong word", "reeboot", 0}, {"empty", "", 0}, {"capital", "Reboot", 0}, {"the word", "reboot", 1}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			camera2K(t, e)
			t.Setenv("AKAM_REBOOT_FAST", "1")
			cam := newFakeCam()
			rebooted, downs := 0, 0
			e.disc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if rebooted > 0 && downs < 3 { // the camera goes down after the restart, then answers again
					downs++
					return nil, errors.New("connection refused")
				}
				c1, c2 := net.Pipe()
				c2.Close()
				return c1, nil
			}
			defer withHooks(func(h *cli.Hooks) {
				h.Control = func(string) (cli.CamControl, error) { return cam, nil }
				h.Reboot = func(string) error { rebooted++; return nil }
			})()
			ss, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"R", 0}, keyRow{"text:" + c.typed, 0}, keyRow{"enter", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
			expectRC(t, r, 0)
			if rebooted != c.reboots {
				t.Errorf("rebooted %d times, want %d\n%s", rebooted, c.reboots, r.out)
			}
			if !strings.Contains(ss.allFrames(), "REBOOT") && !strings.Contains(ss.allFrames(), "Restart salon?") {
				t.Error("the confirmation screen was not shown")
			}
			if c.reboots == 1 && !strings.Contains(r.out+r.err, "is back after") {
				t.Errorf("no wait for the camera:\n%s", r.out)
			}
		})
	}
}

// A camera that never goes down did not restart: the screen says so, never "is back".
func TestRebootOfACameraThatNeverGoesDown(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	t.Setenv("AKAM_REBOOT_FAST", "1")
	e.disc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c1, c2 := net.Pipe()
		c2.Close()
		return c1, nil
	}
	defer withHooks(func(h *cli.Hooks) {
		h.Control = func(string) (cli.CamControl, error) { return newFakeCam(), nil }
		h.Reboot = func(string) error { return nil }
	})()
	_, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"R", 0}, keyRow{"text:reboot", 0}, keyRow{"enter", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	out := r.out + r.err
	if strings.Contains(out, "is back after") || !strings.Contains(out, "never went down") {
		t.Errorf("wrong verdict:\n%s", out)
	}
}

// Esc on the reboot screen cancels without asking anything.
func TestRebootEscCancels(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	rebooted := 0
	defer withHooks(func(h *cli.Hooks) {
		h.Control = func(string) (cli.CamControl, error) { return newFakeCam(), nil }
		h.Reboot = func(string) error { rebooted++; return nil }
	})()
	_, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"R", 0}, keyRow{"text:reboot", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if rebooted != 0 {
		t.Error("rebooted after Esc")
	}
}

// y copies the RTSP link (no password in it); without any clipboard the link is shown and the screen says so.
func TestControlCopiesTheRTSPLink(t *testing.T) {
	for _, ok := range []bool{true, false} {
		e := newEnv(t)
		camera2K(t, e)
		var copied []string
		defer withHooks(func(h *cli.Hooks) {
			h.Control = func(string) (cli.CamControl, error) { return newFakeCam(), nil }
			h.Clipboard = func(s string) bool { copied = append(copied, s); return ok }
		})()
		_, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"y", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
		expectRC(t, r, 0)
		if len(copied) != 1 || !strings.HasPrefix(copied[0], "rtsp://127.0.0.1:") || !strings.HasSuffix(copied[0], "/stream0") || strings.Contains(copied[0], "@") {
			t.Errorf("copied %v", copied)
		}
		out := r.out + r.err
		if ok && !strings.Contains(out, "Copied to the clipboard") {
			t.Errorf("no confirmation:\n%s", out)
		}
		if !ok && !strings.Contains(out, "select the link above") {
			t.Errorf("no fallback:\n%s", out)
		}
	}
}

// Person tracking needs the person detection: the row says so, the camera is not asked, and the Person
// detection line writes detect.enabled and then asks for the restart with the usual typed word.
func TestControlPersonTrackingNeedsPersonDetection(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	cam := newFakeCam()
	cam.settings["track.enabled"] = "0"
	cam.settings["detect.enabled"] = "0"
	defer withHooks(func(h *cli.Hooks) { h.Control = func(string) (cli.CamControl, error) { return cam, nil } })()
	ss, r := runScriptIn(t, e, "",
		keyRow{"enter", 0}, keyRow{"enter", 2},
		keyRow{"left", 5}, // tracking on: refused here, nothing sent
		keyRow{"left", 9}, // person detection on
		keyRow{"esc", 0},  // the restart is not confirmed
		keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	cam.mu.Lock()
	defer cam.mu.Unlock()
	frames := ss.allFrames()
	if !strings.Contains(frames, "needs person detection") {
		t.Errorf("the tracking line does not say it needs person detection:\n%s", frames)
	}
	if len(cam.patches) != 1 || cam.patches[0]["detect.enabled"] != "1" || len(cam.patches[0]) != 1 {
		t.Errorf("patches %v, want only detect.enabled=1", cam.patches)
	}
	if cam.settings["track.enabled"] != "0" {
		t.Error("tracking was switched on without the detection")
	}
	if !strings.Contains(frames, "reboot") {
		t.Error("no restart confirmation after the person detection changed")
	}
}

// The help of the camera page describes what the keys do now (Control and the change log exist).
func TestCameraPageHelpIsNotStale(t *testing.T) {
	e := newEnv(t)
	camera2K(t, e)
	ss, r := runScriptIn(t, e, "", keyRow{"enter", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	var help strings.Builder
	ss.mu.Lock()
	for _, b := range ss.boards {
		help.WriteString(strings.Join(b.Help, "\n"))
	}
	ss.mu.Unlock()
	if !strings.Contains(help.String(), "u updates this camera") {
		t.Fatalf("the camera page was not shown:\n%s", help.String())
	}
	if strings.Contains(help.String(), "coming") || strings.Contains(help.String(), "do nothing yet") {
		t.Errorf("stale help:\n%s", help.String())
	}
}
