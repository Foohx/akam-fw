package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// uniTheme draws the Unicode glyphs without any escape sequence: the goldens are readable text.
func uniTheme() *Theme {
	return NewTheme(Env{Profile: termenv.Ascii, GOOS: "linux", Locale: "en_US.UTF-8"})
}

func screenBoard(n int, f ui.Framer, hot ...string) ui.Board {
	b := ui.Board{Frame: f}
	for i := 0; i < n; i++ {
		r := ui.BoardRow{ID: string(rune('a' + i))}
		if i < len(hot) {
			r.Hot = hot[i]
		}
		b.Rows = append(b.Rows, r)
	}
	return b
}

func screenModel(th *Theme, w, h int, b ui.Board) *sessModel {
	m := newSessModel(th, newSessState())
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.Update(msgBoardSet{b})
	return m
}

func fixtureCameras() []screens.Camera {
	return []screens.Camera{
		{Name: "living-room", Model: "2K", ModelName: "Rotatable 2K", Address: "192.0.2.41", Version: "2.3.1", Latest: "2.4.0",
			Reach: screens.ReachOnline, RTTMs: 12, HasBackup: true, Backup: 12 * 24 * time.Hour, Backups: 4},
		{Name: "garage", Model: "1080p", ModelName: "Indoor 1080p", Address: "192.0.2.52", Version: "1.4.2", Latest: "1.4.2",
			Reach: screens.ReachOnline, RTTMs: 8, HasBackup: true, Backup: 3 * time.Hour, Backups: 1},
		{Name: "front-door", Model: "1080p", ModelName: "Indoor 1080p", Address: "192.0.2.60", Original: true,
			Reach: screens.ReachOnline, RTTMs: 9},
		{Name: "attic", Model: "2K", ModelName: "Rotatable 2K", Address: "192.0.2.44", Version: "2.4.0",
			Reach: screens.ReachOffline, HasBackup: true, Backup: 48 * time.Hour, Backups: 2},
	}
}

func fixtureDash() screens.Dash {
	return screens.Dash{Version: "0.9", Folder: "~/Documents/Akam backups", Notes: []string{"checked 4 s ago", "latest 2K 2.4.0", "1080p 1.4.2"}, Cameras: fixtureCameras()}
}

func fixturePage() screens.Page {
	c := fixtureCameras()[0]
	t := func(r ui.Role, s string) []ui.Span { return []ui.Span{ui.S(r, s)} }
	return screens.Page{Camera: c, Facts: []string{"up 4 d", "clock ok", "-58 dBm"}, Rows: []screens.PageRow{
		{Label: "Update", Desc: t(ui.RoleSec, "2.3.1 → 2.4.0, over SSH, no card needed"), Key: "u"},
		{Label: "Backups", Desc: t(ui.RoleSec, "4 backups, newest 12 days ago"), Key: "b"},
		{Label: "Control", Soon: true, Key: "c"},
		{Label: "Options", Desc: t(ui.RoleSec, "every setting: LED, picture, video, audio, network"), Key: "o"},
		{Label: "Change log", Key: "l", Desc: []ui.Span{ui.S(ui.RoleSec, "3 changes this week, "), ui.S(ui.RoleWarn, "1 made outside the assistant")}},
		{Label: "Passwords", Desc: t(ui.RoleSec, "kept on this computer, hidden until you ask")},
		{Label: "Rename or forget"},
	}}
}

func fixtureSettings() screens.Settings {
	t := func(r ui.Role, s string) []ui.Span { return []ui.Span{ui.S(r, s)} }
	return screens.Settings{Version: "0.9", Rows: []screens.SettingsRow{
		{Section: "BACKUPS", Label: "Backup folder", Value: t(ui.RoleText, "~/Documents/Akam backups"), Note: "212 GB free, local disk"},
		{Section: "NETWORK", Label: "Check cameras on open", Value: screens.Switch([]string{"on", "off"}, 0), Note: "local network, 1.5 s each"},
		{Label: "Look for new versions", Value: screens.Switch([]string{"daily", "off"}, 0), Note: "one request to the source"},
		{Label: "Release source", Value: t(ui.RoleText, "official"), Note: "GitHub releases"},
		{Section: "DISPLAY", Label: "Colours", Value: screens.Switch([]string{"auto", "dark", "light", "none"}, 0)},
		{Section: "THIS COMPUTER", Label: "Check this computer", Value: t(ui.RoleMuted, "›"), Note: "what works, what is not"},
		{Label: "State folder", Value: t(ui.RoleText, "~/.local/state/akam"), Note: "read-only"},
		{Label: "Licences", Value: t(ui.RoleMuted, "›")},
	}}
}

// Each screen as the validated mockups draw it (screens 1a, 1c, 2, 3 and 10a), in text.
func TestScreenGoldens(t *testing.T) {
	th := uniTheme()
	d := fixtureDash()
	narrow := d
	narrow.Notes = nil
	for _, tc := range []struct {
		name string
		b    ui.Board
		w, h int
	}{
		{"screen_dashboard_80x16", screenBoard(4, screens.Dashboard(d)), 80, 16},
		{"screen_dashboard_narrow_48x12", screenBoard(4, screens.Dashboard(narrow)), 48, 12},
		{"screen_firstrun_80x13", screenBoard(3, screens.FirstRunScreen(screens.FirstRun{Version: "0.9", Platform: "linux/amd64", Folder: "~/Documents/Akam backups"})), 80, 13},
		{"screen_camera_80x13", screenBoard(7, screens.CameraPage(fixturePage())), 80, 13},
		{"screen_settings_80x16", screenBoard(8, screens.SettingsScreen(fixtureSettings())), 80, 16},
	} {
		golden(t, tc.name, screenModel(th, tc.w, tc.h, tc.b).View())
	}
}

func TestScreenCursorMovesTheSelection(t *testing.T) {
	m := screenModel(uniTheme(), 80, 16, screenBoard(4, screens.Dashboard(fixtureDash())))
	press(m, "down", "down")
	v := m.View()
	if !strings.Contains(v, "▌ front-door") || strings.Contains(v, "▌ living-room") {
		t.Errorf("the marker did not follow the cursor:\n%s", v)
	}
	if !strings.Contains(v, "╭─ front-door") {
		t.Errorf("the summary box did not follow the cursor:\n%s", v)
	}
}

func TestScreenKeys(t *testing.T) {
	b := screenBoard(2, screens.CameraPage(fixturePage()), "u", "b")
	b.Keys = []ui.BoardKey{{Key: "esc"}, {Key: "left"}}
	m := screenModel(uniTheme(), 80, 13, b)
	press(m, "b", "u", "left", "right", "j", "k", "h", "l")
	got := drain(m)
	if len(got) != 3 || got[0].key != "enter" || got[0].row != 1 || got[1].key != "enter" || got[1].row != 0 || got[2].key != "left" {
		t.Errorf("events %v", got)
	}
}

// No colour support (NO_COLOR, ASCII profile) loses nothing: the text is the same, the glyphs fall back.
func TestScreenASCIIKeepsEveryWord(t *testing.T) {
	th := NewTheme(Env{Profile: termenv.Ascii, ASCII: true})
	v := screenModel(th, 80, 16, screenBoard(4, screens.Dashboard(fixtureDash()))).View()
	for _, want := range []string{"> living-room", "* 2.3.1 -> 2.4.0", "^ update", "v up to date", "! no backup", "o offline", "up/down move"} {
		if !strings.Contains(v, want) {
			t.Errorf("ASCII dashboard lacks %q:\n%s", want, v)
		}
	}
	for _, l := range strings.Split(v, "\n") {
		for _, r := range l {
			if r > 126 {
				t.Errorf("non-ASCII %q in %q", r, l)
				break
			}
		}
	}
}

// The palette on screen: the chip, the selected row, the brand-red keys, the amber update, and a
// light terminal switches to the light set.
func TestScreenColours(t *testing.T) {
	dark := NewTheme(Env{Profile: termenv.TrueColor, GOOS: "linux", Locale: "en_US.UTF-8"})
	v := screenModel(dark, 80, 16, screenBoard(4, screens.Dashboard(fixtureDash()))).View()
	for name, want := range map[string]string{
		"chip bg red-500":     "48;2;214;31;56",
		"selected row bg":     "48;2;34;18;26",
		"brand red keys":      "38;2;255;77;99",
		"amber update":        "38;2;245;181;68",
		"green online":        "38;2;60;220;151",
		"header rule red-700": "38;2;147;18;36",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("%s: %q not in the dark dashboard", name, want)
		}
	}
	light := NewTheme(Env{Profile: termenv.TrueColor, Light: true, GOOS: "linux", Locale: "en_US.UTF-8"})
	v = screenModel(light, 80, 16, screenBoard(4, screens.Dashboard(fixtureDash()))).View()
	for name, want := range map[string]string{
		"pale red selected row": "48;2;251;231;234",
		"brand red-600":         "38;2;184;23;44",
		"light amber":           "38;2;138;89;0",
		"light green":           "38;2;18;121;73",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("%s: %q not in the light dashboard", name, want)
		}
	}
	if strings.Contains(v, "255;77;99") {
		t.Error("the dark brand red leaked into the light theme")
	}
	// NO_COLOR keeps the marker and bold, and no colour code at all
	nc := NewTheme(Env{Profile: termenv.ANSI, NoColor: true, GOOS: "linux", Locale: "en_US.UTF-8"})
	v = screenModel(nc, 80, 16, screenBoard(4, screens.Dashboard(fixtureDash()))).View()
	if colourCode.MatchString(v) || !strings.Contains(v, "▌") {
		t.Errorf("NO_COLOR dashboard: colour code or no marker")
	}
}

// Control characters of a camera name (it comes from the network) never reach the screen.
func TestScreenNamesAreCleaned(t *testing.T) {
	d := fixtureDash()
	d.Cameras[0].Name = "li\x1b[2Jving"
	v := screenModel(NewTheme(Env{Profile: termenv.Ascii, GOOS: "linux", Locale: "en_US.UTF-8"}), 80, 16, screenBoard(4, screens.Dashboard(d))).View()
	if strings.ContainsRune(v, '\x1b') {
		t.Errorf("escape on screen: %q", v)
	}
}

// Every line stays inside the window, at every size.
func TestScreensFitTheWindow(t *testing.T) {
	th := uniTheme()
	for _, w := range []int{40, 48, 59, 60, 70, 80, 120} {
		for name, b := range map[string]ui.Board{
			"dash": screenBoard(4, screens.Dashboard(fixtureDash())), "page": screenBoard(7, screens.CameraPage(fixturePage())),
			"settings": screenBoard(8, screens.SettingsScreen(fixtureSettings())),
		} {
			for _, l := range strings.Split(screenModel(th, w, 20, b).View(), "\n") {
				if lw := lipgloss.Width(l); lw > w {
					t.Errorf("%s at %d columns: line of %d columns: %q", name, w, lw, l)
				}
			}
		}
	}
}
