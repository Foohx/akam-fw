package tui

import (
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

func fixtureControl() screens.Control {
	return screens.Control{Camera: "living-room", Online: true, Status: "online · Akam 2.3.1", CanPTZ: true,
		Live:   []string{"up 4 d 02:11 · Wi-Fi -58 dBm · day", "head pan 1200 tilt 340"},
		Stream: "rtsp://192.0.2.41:554/stream0",
		Rows: []screens.CtlRow{
			{Label: "Front LED", Choices: []string{"auto", "on", "off"}, Cur: 2, Known: true, Applied: true},
			{Label: "Night vision", Choices: []string{"auto", "off"}, Cur: 0, Known: true},
			{Label: "Brightness", Slider: true, Val: 62, Max: 100, Known: true},
			{Label: "Contrast", Slider: true, Val: 50, Max: 100, Known: true},
			{Label: "Motion detection", Choices: []string{"on", "off"}, Cur: 0, Known: true, Note: "sensitivity 3"},
			{Label: "Person tracking", Choices: []string{"on", "off"}, Cur: 0, Known: true},
			{Label: "Microphone", Choices: []string{"on", "off"}, Cur: 0, Known: true},
			{Label: "MQTT", Choices: []string{"on", "off"}, Cur: 0, Known: true},
			{Label: "ONVIF", Choices: []string{"on", "off"}, Cur: 1, Known: true},
		}}
}

func TestControlScreenGoldens(t *testing.T) {
	th := uniTheme()
	ptz := screens.PTZ{Camera: "living-room", Moving: "right", Pan: 1200, Tilt: 340, PanMax: 4000, TiltMax: 2160, Speed: 0, SpeedTxt: "slow"}
	reboot := screens.Reboot{Camera: "living-room", Online: true, Typed: "reb"}
	for _, tc := range []struct {
		name string
		b    ui.Board
		w, h int
	}{
		{"screen_control_80x18", screenBoard(9, screens.ControlScreen(fixtureControl())), 80, 18},
		{"screen_control_48x18", screenBoard(9, screens.ControlScreen(fixtureControl())), 48, 18},
		{"screen_ptz_80x14", screenBoard(0, screens.PTZScreen(ptz)), 80, 14},
		{"screen_ptz_48x14", screenBoard(0, screens.PTZScreen(ptz)), 48, 14},
		{"screen_ptz_norange_80x14", screenBoard(0, screens.PTZScreen(screens.PTZ{Camera: "living-room", Pan: 1200, Tilt: 340, SpeedTxt: "slow"})), 80, 14},
		{"screen_reboot_80x12", screenBoard(0, screens.RebootScreen(reboot)), 80, 12},
		{"screen_reboot_48x12", screenBoard(0, screens.RebootScreen(reboot)), 48, 12},
	} {
		golden(t, tc.name, screenModel(th, tc.w, tc.h, tc.b).View())
	}
}

// Control, PTZ and reboot never rely on colour: the current choice is in brackets, the arrow in use is
// named in the top line, the reboot box says REBOOT.
func TestControlScreensCarryTheirStatesInText(t *testing.T) {
	th := uniTheme()
	v := screenModel(th, 80, 18, screenBoard(9, screens.ControlScreen(fixtureControl()))).View()
	for _, want := range []string{"[off]", "[auto]", "✓ applied", "━", "rtsp://192.0.2.41:554/stream0"} {
		if !strings.Contains(v, want) {
			t.Errorf("control lacks %q:\n%s", want, v)
		}
	}
	p := screenModel(th, 80, 14, screenBoard(0, screens.PTZScreen(screens.PTZ{Camera: "a", Moving: "left", Pan: -1, Tilt: -1, SpeedTxt: "slow"}))).View()
	if !strings.Contains(p, "moving left") || !strings.Contains(p, "not known") {
		t.Errorf("ptz:\n%s", p)
	}
	r := screenModel(th, 80, 14, screenBoard(0, screens.RebootScreen(screens.Reboot{Camera: "a", Wait: "12 s"}))).View()
	if !strings.Contains(r, "! REBOOT") || !strings.Contains(r, "12 s") {
		t.Errorf("reboot:\n%s", r)
	}
}

// A Capture board is a text field: typed characters and Backspace edit it, Enter and Esc are reported.
func TestCaptureBoardTypesText(t *testing.T) {
	b := screenBoard(1, screens.RebootScreen(screens.Reboot{Camera: "a"}))
	b.Capture = true
	m := screenModel(uniTheme(), 80, 12, b)
	press(m, "r", "e", "b", "x", "backspace", "o")
	press(m, "enter", "esc")
	got := drain(m)
	var keys []string
	for _, ev := range got {
		keys = append(keys, ev.key)
	}
	want := "text:r text:re text:reb text:rebx text:reb text:rebo enter esc"
	if strings.Join(keys, " ") != want {
		t.Errorf("events %q, want %q", strings.Join(keys, " "), want)
	}
}

// What was typed in a Capture board (the reboot word) does not come back when the screen is opened again.
func TestCaptureBoardStartsEmptyEachTime(t *testing.T) {
	b := screenBoard(1, screens.RebootScreen(screens.Reboot{Camera: "a"}))
	b.Capture = true
	m := screenModel(uniTheme(), 80, 12, b)
	press(m, "r", "e", "b")
	m.Update(msgBoardSet{ui.Board{Rows: []ui.BoardRow{{ID: "x"}}}}) // Esc: back to the control screen
	m.Update(msgBoardSet{b})                                        // opened again
	drain(m)
	press(m, "o")
	got := drain(m)
	if len(got) != 1 || got[0].key != "text:o" {
		t.Errorf("events %v, want a single text:o (the old text must be gone)", got)
	}
}
