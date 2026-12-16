package screens

import (
	"fmt"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// Screens 7, 8 and 11c: control of a camera (live state and quick settings), the PTZ with the arrow
// keys, and the typed confirmation of a reboot.

// CtlRow is one quick setting: a choice (the current one in brackets) or a slider.
type CtlRow struct {
	Label   string
	Choices []string // a choice row; Cur is the index of the current one (-1: not known)
	Cur     int
	Slider  bool // a slider row: Val of Max
	Val     int
	Max     int
	Note    string // "sensitivity 3"
	Applied bool   // "✓ applied" after a change made here
	Known   bool   // false: the camera did not report it (the row shows "-")
}

// Control is the data of screen 7.
type Control struct {
	Camera string
	Status string   // "online · Akam 2.3.1"
	Online bool     // the dot
	Live   []string // the lines of LIVE (already text)
	Stream string   // the RTSP link
	Rows   []CtlRow
	CanPTZ bool
}

func slider(val, top, width int, g ui.ScreenGlyphs) row {
	if top <= 0 {
		top = 1
	}
	pos := min(max(val, 0), top) * (width - 1) / top
	bar := "━"
	if g.Dot != "·" {
		bar = "-"
	}
	return join(text(ui.RoleBrand, strings.Repeat(bar, pos)), text(ui.RoleBrand, sliderKnob(g)), text(ui.RoleDim, strings.Repeat(bar, width-1-pos)))
}

func sliderKnob(g ui.ScreenGlyphs) string {
	if g.Dot != "·" {
		return "O"
	}
	return "●"
}

// ControlScreen is screen 7.
func ControlScreen(d Control) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		dot := g.Offline
		role := ui.RoleMuted
		if d.Online {
			dot, role = g.Online, ui.RoleOK
		}
		ks := []string{"↑↓", "move", "←→", "change"}
		if d.CanPTZ {
			ks = append(ks, "p", "PTZ")
		}
		ks = append(ks, "y", "copy link", "l", "change log", "R", "reboot…", "Esc", "back")
		sc := ui.Screen{
			Left:  crumbs(g, d.Camera, "Control"),
			Right: join(text(role, dot), text(ui.RoleText, " "), text(ui.RoleMuted, d.Status)),
			Keys:  keys(g, ks...),
		}
		for i, l := range d.Live {
			label := "         "
			if i == 0 {
				label = " LIVE    "
			}
			if i == 0 {
				sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleMuted, label), text(ui.RoleText, l))})
			} else {
				sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, label), text(ui.RoleText, l))})
			}
		}
		if d.Stream != "" {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleMuted, " STREAM  "), text(ui.RoleText, d.Stream))})
		}
		sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, "QUICK SETTINGS"))})
		for i, r := range d.Rows {
			sel := i == cursor
			var val row
			switch {
			case !r.Known:
				val = text(ui.RoleMuted, "-")
			case r.Slider:
				val = join(slider(r.Val, r.Max, 12, g), text(ui.RoleText, fmt.Sprintf("  %d", r.Val)))
			default:
				val = Switch(r.Choices, r.Cur)
				if sel && r.Cur >= 0 {
					for k := range val {
						if val[k].Role == ui.RoleBold {
							val[k].Role = ui.RoleHere
						}
					}
				}
			}
			note := text(ui.RoleSec, r.Note)
			if r.Applied {
				note = text(ui.RoleOK, g.Tick+" applied")
			}
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: sel, Left: join(text(ui.RoleText, pad(r.Label, 20)), padCell(val, max(16, min(24, width-3-20-10))), note)})
		}
		return sc
	}
}

// PTZ is the data of screen 8.
type PTZ struct {
	Camera   string
	Moving   string // "right", "left", "up", "down" or ""
	Pan      int    // -1: not known
	Tilt     int
	PanMax   int
	TiltMax  int
	Speed    int // 0..2
	SpeedTxt string
	Steps    bool   // the camera moves by single steps (no held velocity)
	Problem  string // "the head is parked": shown instead of the hint
}

func arrowRole(d PTZ, dir string) ui.Role {
	if d.Moving == dir {
		return ui.RoleHere
	}
	return ui.RoleMuted
}

// PTZScreen is screen 8: the arrows move the head, nothing else does.
func PTZScreen(d PTZ) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left: crumbs(g, d.Camera, "Control", "PTZ"),
			Keys: keys(g, "←↑↓→", "move", "+ -", "speed", "h", "home", "k", "park", "Esc", "back"),
		}
		if g.Dot != "·" {
			sc.Keys[0].Key = "arrows"
		}
		up, down, left, right, mid := "▲", "▼", "◀", "▶", "●"
		if g.Dot != "·" {
			up, down, left, right, mid = "^", "v", "<", ">", "o"
		}
		if d.Moving != "" {
			sc.Right = text(ui.RoleBrand, right+" moving "+d.Moving)
		}
		bar := func(v, mx, w int) row {
			if v < 0 {
				return text(ui.RoleMuted, "not known")
			}
			if mx <= 0 { // the camera did not give the range of this axis: the number, no scale
				return join(text(ui.RoleText, fmt.Sprint(v)), text(ui.RoleMuted, "  (range not reported)"))
			}
			return join(slider(v, mx, w, g), text(ui.RoleText, fmt.Sprintf("  %d", v)))
		}
		sc.Body = append(sc.Body, ui.ScreenLine{},
			ui.ScreenLine{Left: join(text(ui.RoleText, "          "), text(arrowRole(d, "up"), up), text(ui.RoleText, "            "), text(ui.RoleMuted, "pan   "), bar(d.Pan, d.PanMax, 24))},
			ui.ScreenLine{Left: join(text(ui.RoleText, "       "), text(arrowRole(d, "left"), left), text(ui.RoleText, "  "), text(ui.RoleBold, mid), text(ui.RoleText, "  "), text(arrowRole(d, "right"), right), text(ui.RoleText, "         "), text(ui.RoleMuted, "tilt  "), bar(d.Tilt, d.TiltMax, 24))},
			ui.ScreenLine{Left: join(text(ui.RoleText, "          "), text(arrowRole(d, "down"), down), text(ui.RoleText, "            "), text(ui.RoleMuted, "speed "), slider(d.Speed, 2, 8, g), text(ui.RoleText, "  "+d.SpeedTxt))},
			ui.ScreenLine{})
		hint := "Hold an arrow to move. The head stops on its own a moment after you let go."
		easy := "Easy on the motors: slow by default, 4 commands a second at most."
		if width < 70 {
			hint, easy = "Hold an arrow to move; it stops when you let go.", "Slow by default, 4 commands a second at most."
		}
		if d.Steps {
			hint = "This camera moves one step per key press (no held move)."
		}
		line := join(text(ui.RoleText, "   "), text(ui.RoleSec, hint))
		if d.Problem != "" {
			line = join(text(ui.RoleText, "   "), text(ui.RoleWarn, g.Warn+" "+d.Problem))
		}
		sc.Body = append(sc.Body, ui.ScreenLine{Left: line}, ui.ScreenLine{},
			ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleKey, pad("h", 5)), text(ui.RoleText, pad("Home", 10)), text(ui.RoleSec, "back to the home position"))},
			ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleKey, pad("k", 5)), text(ui.RoleText, pad("Park", 10)), text(ui.RoleSec, "turn the lens away, for privacy"))},
			ui.ScreenLine{},
			ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleMuted, easy))})
		return sc
	}
}

// RebootWord is the word typed to confirm a restart.
const RebootWord = "reboot"

// Reboot is the data of screen 11c.
type Reboot struct {
	Camera string
	Online bool
	Typed  string // what was typed so far
	Wait   string // "12 s" while the camera restarts, "" before
}

// RebootScreen is screen 11c: the amber box and the word to type.
func RebootScreen(d Reboot) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  crumbs(g, d.Camera, "Control", "Reboot"),
			Right: text(ui.RoleMuted, map[bool]string{true: "online", false: "offline"}[d.Online]),
			Keys:  keys(g, "Enter", "confirm", "Esc", "cancel"),
		}
		sc.Body = []ui.ScreenLine{{}, {Box: &ui.ScreenBox{Title: text(ui.RoleChipY, " "+g.Warn+" REBOOT "), Role: ui.RoleWarn, Lines: []ui.BoxLine{
			text(ui.RoleBold, "Restart "+d.Camera+"?"),
			nil,
			text(ui.RoleText, "Video stops for about 40 s. Settings and recordings are kept."),
			nil,
			join(text(ui.RoleText, "Type "), text(ui.RoleBold, RebootWord), text(ui.RoleText, " to confirm:  "+d.Typed), text(ui.RoleCur, " ")),
		}}}}
		if d.Wait != "" {
			sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleMuted, "then:  "), text(ui.RoleBrand, "⠹ "), text(ui.RoleSec, "Restarting… waiting for "+d.Camera+" to come back   "+d.Wait))})
		}
		return sc
	}
}
