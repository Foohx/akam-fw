//go:build akamtest

package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/profile"
)

// config show --reveal: the only place where the kept passwords and Wi-Fi are printed.

const (
	pwGarage     = "garage-pass-9090"
	pwGarageWifi = "garage-wifi-7373"
)

// revealEnv has camera salon (model and address in its state, all secrets kept) and camera garage (Wi-Fi only).
func revealEnv(t *testing.T) *env {
	e := cfgEnv(t)
	st := "camera_ip=192.0.2.11\ncamera_model=lsc-indoor-1080p-ak3918\n"
	if err := os.WriteFile(filepath.Join(e.state, "cameras", "salon", "state"), []byte(st), 0o600); err != nil {
		if os.MkdirAll(filepath.Join(e.state, "cameras", "salon"), 0o700) != nil || os.WriteFile(filepath.Join(e.state, "cameras", "salon", "state"), []byte(st), 0o600) != nil {
			t.Fatal(err)
		}
	}
	e.writeCfg(e.cameraPlace("salon"), "auth.enabled", "1", "auth.user", "viewer", "mqtt.enabled", "1", "mqtt.host", "broker.lan", "mqtt.user", "bob")
	e.writeSecrets(e.cameraPlace("salon"), profile.AuthPassword, pwStream, profile.AuthPasswordUser, "viewer",
		profile.MQTTPassword, pwMqtt, profile.MQTTPasswordHost, "broker.lan", profile.MQTTPasswordUser, "bob",
		profile.WifiSSID, "HomeNet", profile.WifiPassword, pwWifi)
	e.garage("camera_ip=192.0.2.12\ncamera_model=other-2k\n")
	e.writeSecrets(e.cameraPlace("garage"), profile.WifiSSID, "GarageNet", profile.WifiPassword, pwGarageWifi,
		profile.AuthPassword, pwGarage, profile.AuthPasswordUser, "guard")
	return e
}

func (e *env) allLogs() string {
	all := e.logText()
	filepath.Walk(e.state, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".log") {
			b, _ := os.ReadFile(p)
			all += string(b)
		}
		return nil
	})
	return all
}

func TestRevealShowsTheKeptSecretsOfThisCameraAfterAYes(t *testing.T) {
	e := revealEnv(t)
	r := e.cr("y\n", "config", "show", "--reveal")
	expectRC(t, r, 0)
	contains(t, r.err, "Show them? [y/N]")
	contains(t, r.out, "On screen only", "Camera salon", "lsc-indoor-1080p-ak3918", "192.0.2.11",
		"Wi-Fi network:  HomeNet", "Wi-Fi password: "+pwWifi,
		"Video user:     viewer", "Video password: "+pwStream,
		"MQTT broker:    broker.lan", "MQTT user:      bob", "MQTT password:  "+pwMqtt)
	notContains(t, r.out, "Camera garage", pwGarage, pwGarageWifi, "GarageNet")
}

func TestRevealShowsNothingWithoutTheExplicitRequest(t *testing.T) {
	e := revealEnv(t)
	all := []string{pwStream, pwMqtt, pwWifi, "HomeNet", pwGarage, pwGarageWifi, "GarageNet"}
	for _, args := range [][]string{{"config", "show"}, {"config", "show", "--global"}, {"config"}, {"cameras"}, {"status"}} {
		r := e.cr("", args...)
		notContains(t, r.out+r.err, all...)
	}
	// the default show still says only set / not set
	r := e.cr("", "config", "show")
	expectRC(t, r, 0)
	contains(t, r.out, "video password: set   MQTT password: set   Wi-Fi: set")
	// the answer is No (Enter, n, end of input): nothing is shown
	for _, in := range []string{"\n", "n\n", ""} {
		r = e.cr(in, "config", "show", "--reveal")
		expectRC(t, r, 0)
		contains(t, r.out, "Nothing was shown")
		notContains(t, r.out+r.err, all...)
	}
	// no terminal and no --yes: refused, nothing shown
	t.Setenv("AKAM_FORCE_TTY", "")
	r = e.runRaw("y\n", "--no-color", "--state-dir", e.state, "config", "show", "--reveal")
	expectRC(t, r, 1)
	contains(t, r.out+r.err, "--yes")
	notContains(t, r.out+r.err, all...)
	// --yes is the explicit way for a script
	r = e.runRaw("", "--no-color", "--state-dir", e.state, "config", "show", "--reveal", "--yes")
	expectRC(t, r, 0)
	contains(t, r.out, pwWifi, pwStream)
	// the options only go with show --reveal
	expectRC(t, e.cr("", "config", "show", "--yes"), 2)
	expectRC(t, e.cr("", "config", "show", "--all"), 2)
	expectRC(t, e.cr("", "config", "save-local", "--reveal"), 2)
	expectRC(t, e.cr("", "config", "show", "--reveal", "--all", "--global"), 2)
}

func TestRevealEveryCamera(t *testing.T) {
	e := revealEnv(t)
	r := e.cr("y\n", "config", "show", "--reveal", "--all")
	expectRC(t, r, 0)
	contains(t, r.out+r.err, "of every camera are about to be shown")
	contains(t, r.out, "Camera salon", "Camera garage", "other-2k", "192.0.2.12",
		pwStream, pwMqtt, pwWifi, "HomeNet", "GarageNet", pwGarageWifi, pwGarage, "Video user:     guard")
	// a camera with nothing kept says so
	e.rememberCamera("shed", "127.0.0.1")
	r = e.cr("y\n", "config", "show", "--reveal", "--all")
	i := strings.Index(r.out, "Camera shed")
	if i < 0 || strings.Count(r.out[i:], "(not kept)") < 6 {
		t.Errorf("shed: %q", r.out)
	}
	// another camera by name
	r = e.runRaw("y\n", "--no-color", "--state-dir", e.state, "--camera", "garage", "config", "show", "--reveal")
	expectRC(t, r, 0)
	contains(t, r.out, "Camera garage", pwGarage)
	notContains(t, r.out, pwStream, pwWifi)
}

func TestRevealTheGlobalConfig(t *testing.T) {
	e := revealEnv(t)
	e.writeSecrets(e.globalPlace(), profile.WifiSSID, "TemplateNet", profile.WifiPassword, "template-wifi-1212")
	r := e.cr("y\n", "config", "show", "--reveal", "--global")
	expectRC(t, r, 0)
	contains(t, r.out, "Global config", "TemplateNet", "template-wifi-1212")
	notContains(t, r.out, pwStream, pwWifi)
}

func TestRevealNeverReachesTheLog(t *testing.T) {
	e := revealEnv(t)
	r := e.cr("y\n", "config", "show", "--reveal", "--all")
	expectRC(t, r, 0)
	contains(t, r.out, pwWifi, pwStream, pwMqtt, "HomeNet")
	logs := e.allLogs()
	if logs == "" {
		t.Fatal("no log to look at")
	}
	notContains(t, logs, pwWifi, pwStream, pwMqtt, pwGarage, pwGarageWifi, "HomeNet", "GarageNet")
	for _, c := range e.cam.Commands() {
		notContains(t, c, pwWifi, pwStream, pwMqtt)
	}
}

// The passwords the user chooses are kept for the camera, in a private file, and nowhere else.
func TestChosenPasswordsAreKeptForRevealing(t *testing.T) {
	e := cfgEnv(t)
	e.needHelpers()
	r1 := e.cr("viewer\n"+pwStream+"\n"+pwStream+"\n", "rtsp-auth", "set")
	expectRC(t, r1, 0)
	r2 := e.cr("broker.lan\n1883\nbob\n"+pwMqtt+"\ny\nn\n", "mqtt", "set")
	expectRC(t, r2, 0)
	sec, err := profile.Load(e.cameraPlace("salon"), profile.Secrets)
	if err != nil || sec.Get(profile.AuthPassword) != pwStream || sec.Get(profile.AuthPasswordUser) != "viewer" ||
		sec.Get(profile.MQTTPassword) != pwMqtt || sec.Get(profile.MQTTPasswordHost) != "broker.lan" || sec.Get(profile.MQTTPasswordUser) != "bob" {
		t.Fatalf("kept: %v %v", sec, err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(e.cameraPlace("salon").Secrets); st.Mode().Perm() != 0o600 {
			t.Errorf("secrets mode %v", st.Mode().Perm())
		}
	}
	e.noSecretsAnywhere(r1, pwStream)
	e.noSecretsAnywhere(r2, pwMqtt)
	r := e.cr("y\n", "config", "show", "--reveal")
	expectRC(t, r, 0)
	contains(t, r.out, "Video password: "+pwStream, "MQTT password:  "+pwMqtt)
	// switching MQTT off removes its kept password
	expectRC(t, e.cr("y\n", "mqtt", "forget"), 0)
	sec, _ = profile.Load(e.cameraPlace("salon"), profile.Secrets)
	if sec.Has(profile.MQTTPassword) || !sec.Has(profile.AuthPassword) {
		t.Errorf("after mqtt forget: %v", sec)
	}
}

// The terminal menu: Configs > Show the passwords and Wi-Fi > this camera, with its own question.
func TestRevealFromTheMenu(t *testing.T) {
	e := revealEnv(t)
	r := e.cr("9\n9\n1\ny\n10\n") // Configs > Show... > camera salon > yes > Quit
	expectRC(t, r, 0)
	contains(t, r.out, "Show the passwords and Wi-Fi", "Wi-Fi password: "+pwWifi, "Video password: "+pwStream)
	notContains(t, r.out, pwGarageWifi)
	notContains(t, e.allLogs(), pwWifi, pwStream, pwMqtt)
	// No: nothing shown
	r = e.cr("9\n9\n2\nn\n10\n") // ... every camera > no
	expectRC(t, r, 0)
	notContains(t, r.out+r.err, pwWifi, pwGarageWifi, pwStream)
}
