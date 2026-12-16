package tui

import (
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

func fixtureChangeLog() screens.ChangeLog {
	return screens.ChangeLog{Camera: "living-room", Source: "all", Rows: []screens.ChangeRow{
		{When: "Dec 10 14:03", Setting: "image.brightness", From: "50", To: "62", Source: "assistant", Detail: "Dec 10 2026, 14:03:22 · by the assistant, from Control"},
		{When: "Dec 10 09:41", Setting: "led.mode", From: "auto", To: "off", Source: "outside", Outside: true, Detail: "Dec 10 2026, 09:41:07 · noticed by the assistant"},
		{When: "Dec 09 21:15", Setting: "security.rtsp_auth", Hidden: true, Source: "assistant", Detail: "Dec 09 2026, 21:15:00 · by the assistant, from Options"},
		{When: "Nov 28 18:02", Setting: "net.ssid", From: "home-wifi", To: "home-wifi-5g", Source: "install", Detail: "Nov 28 2026, 18:02:11 · by the install"},
		{When: "Nov 28 18:02", Setting: "net.wifi_psk", Hidden: true, Source: "sd card", Detail: "Nov 28 2026, 18:02:11 · from the SD card"},
		{When: "Nov 28 18:01", Setting: "video.bitrate_kbps", From: "2048", To: "1536", Source: "install", Detail: "Nov 28 2026, 18:01:50 · by the install"},
	}}
}

func TestChangeLogScreenGoldens(t *testing.T) {
	th := uniTheme()
	for _, tc := range []struct {
		name string
		w, h int
	}{{"screen_changelog_80x16", 80, 16}, {"screen_changelog_48x16", 48, 16}} {
		golden(t, tc.name, screenModel(th, tc.w, tc.h, screenBoard(6, screens.ChangeLogScreen(fixtureChangeLog()))).View())
	}
}

// A secret never shows a value, and "outside" carries its glyph and its word.
func TestChangeLogScreenHidesSecretsAndFlagsOutside(t *testing.T) {
	v := screenModel(uniTheme(), 80, 16, screenBoard(6, screens.ChangeLogScreen(fixtureChangeLog()))).View()
	if strings.Count(v, "changed (value hidden)") != 2 || !strings.Contains(v, "! outside") || !strings.Contains(v, "= not made by the assistant") {
		t.Errorf("screen:\n%s", v)
	}
	empty := screens.ChangeLog{Camera: "x", Source: "all"}
	if v := screenModel(uniTheme(), 80, 8, screenBoard(0, screens.ChangeLogScreen(empty))).View(); !strings.Contains(v, "Nothing to show") {
		t.Errorf("empty:\n%s", v)
	}
}
