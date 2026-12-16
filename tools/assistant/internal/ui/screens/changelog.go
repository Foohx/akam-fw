package screens

import (
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// ChangeRow is one line of the change log (screen 9).
type ChangeRow struct {
	When, Setting string
	From, To      string
	Hidden        bool   // a secret: the value is not kept
	Source        string // assistant, install, sd card, outside
	Outside       bool
	Detail        string // the sentence under the table when the row is selected: "Dec 10 2026, 14:03:22 · by the assistant, from Control"
}

// ChangeLog is the data of screen 9.
type ChangeLog struct {
	Camera string
	Source string // the filter shown: "all", "assistant", ...
	Filter string // the setting filter, "" when none
	Rows   []ChangeRow
}

// ChangeLogScreen is screen 9: who changed what, and when, for one camera.
func ChangeLogScreen(d ChangeLog) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		right := plural(len(d.Rows), "entry", "entries") + " " + g.Dot + " source: " + d.Source
		if d.Filter != "" {
			right += " " + g.Dot + " " + d.Filter
		}
		sc := ui.Screen{
			Left:  crumbs(g, d.Camera, "Change log"),
			Right: text(ui.RoleMuted, right),
			Keys:  keys(g, "↑↓", "move", "/", "filter", "Tab", "source", "e", "export", "Esc", "back"),
		}
		if len(d.Rows) == 0 {
			sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleSec, "Nothing to show. Settings changed with the assistant, and changes made elsewhere, appear here."))})
			return sc
		}
		var cells [][]row
		outside := false
		for _, r := range d.Rows {
			var change row
			switch {
			case r.Hidden:
				change = text(ui.RoleMuted, "changed (value hidden)")
			case r.From == "":
				change = text(ui.RoleText, "set to "+r.To)
			default:
				change = text(ui.RoleText, r.From+" "+g.Arrow+" "+r.To)
			}
			src := text(ui.RoleText, r.Source)
			if r.Outside {
				src = text(ui.RoleWarn, g.Warn+" outside")
				outside = true
			}
			cells = append(cells, []row{text(ui.RoleText, r.When), text(ui.RoleText, r.Setting), change, src})
		}
		hdr, lines, _ := table(width, []tcol{{"WHEN", 3}, {"SETTING", 0}, {"CHANGE", 0}, {"SOURCE", 2}}, cells)
		cursor = min(max(cursor, 0), len(lines)-1)
		markSel(lines, cursor)
		sc.Body = append(sc.Body, hdr)
		sc.Body = append(sc.Body, lines...)
		sel := d.Rows[cursor]
		var change string
		switch {
		case sel.Hidden:
			change = "changed (value hidden)"
		case sel.From == "":
			change = "set to " + sel.To
		default:
			change = sel.From + " " + g.Arrow + " " + sel.To
		}
		sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Box: &ui.ScreenBox{Title: text(ui.RoleBold, sel.Setting), Role: ui.RoleDim,
			Lines: []ui.BoxLine{join(text(ui.RoleText, change), text(ui.RoleMuted, " "+g.Dot+" "), text(ui.RoleText, sel.Detail))}}})
		if outside {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleWarn, g.Warn+" outside"),
				text(ui.RoleMuted, " = not made by the assistant; the time is when it was noticed."))})
		}
		return sc
	}
}
