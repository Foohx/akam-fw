//go:build akamtest

package cli

import (
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/profile"
	"github.com/Foohx/akam-fw/tools/assistant/internal/state"
)

// The 2K install (the setup answers, kept once the card is ready) and the 2K options (keep2K, after a signed PATCH)
// keep what the user chose for the camera; a removed password removes its copy.
func TestKeepChosenAndKeep2K(t *testing.T) {
	a, _ := setupApp("")
	a.Cams = &state.Cameras{Base: t.TempDir(), Name: "salon"}
	load := func() *profile.File {
		f, err := profile.LoadOrNew(a.cameraPlace("salon"), profile.Secrets)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// the install: stream login and MQTT login of the setup answers
	a.keepChosen("viewer", "stream-pass-1234", "broker.lan", "ha", "mqtt-pass-5678")
	s := load()
	if s.Get(profile.AuthPassword) != "stream-pass-1234" || s.Get(profile.AuthPasswordUser) != "viewer" ||
		s.Get(profile.MQTTPassword) != "mqtt-pass-5678" || s.Get(profile.MQTTPasswordHost) != "broker.lan" || s.Get(profile.MQTTPasswordUser) != "ha" {
		t.Fatalf("install: %v", s)
	}
	// nothing chosen: nothing changes
	a.keepChosen("", "", "", "", "")
	if load().Get(profile.AuthPassword) != "stream-pass-1234" {
		t.Error("an empty choice erased the kept password")
	}
	// a new stream password alone keeps the recorded user
	a.keepChosen("", "newer-pass-9999", "", "", "")
	if s = load(); s.Get(profile.AuthPassword) != "newer-pass-9999" || s.Get(profile.AuthPasswordUser) != "viewer" {
		t.Fatalf("password alone: %v", s)
	}
	// MQTT forgotten on the camera: its copy goes
	a.keep2K(map[string]string{"mqtt.password": "", "mqtt.host": ""}, map[string]akamapi.KeyResult{"mqtt.password": {OK: true}})
	if s = load(); s.Has(profile.MQTTPassword) || !s.Has(profile.AuthPassword) {
		t.Fatalf("after mqtt forget: %v", s)
	}
	// a refused change keeps nothing
	a.keep2K(map[string]string{"rtsp.user": "x", "rtsp.password": "refused-pass-0000"}, map[string]akamapi.KeyResult{"rtsp.password": {OK: false}})
	if load().Get(profile.AuthPassword) != "newer-pass-9999" {
		t.Error("a refused password was kept")
	}
}
