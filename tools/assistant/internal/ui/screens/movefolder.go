package screens

import "github.com/Foohx/akam-fw/tools/assistant/internal/ui"

// MoveFolder is the data of screen 10b: the new backup folder and what to do with the backups that are
// in the current one.
type MoveFolder struct {
	New    string // the folder typed, with ~
	Check  string // "local disk, 210 GB free, writable"
	Warn   bool   // the check found something to read (cloud folder)
	Counts string // "4 cameras, 11 backups, 3.2 GB"
}

// MoveChoices are the four answers, in order.
var MoveChoices = []struct{ Label, Note string }{
	{"Copy, verify, keep the old folder", "recommended, nothing is deleted"},
	{"Move", "verified copy, asks before deleting"},
	{"Leave them where they are", "both folders stay readable"},
	{"Cancel", ""},
}

// MoveFolderScreen is screen 10b.
func MoveFolderScreen(d MoveFolder) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left: crumbs(g, "Settings", "Backup folder"),
			Keys: keys(g, "↑↓", "move", "Enter", "choose", "Esc", "back"),
		}
		mark, role := g.Tick, ui.RoleOK
		if d.Warn {
			mark, role = g.Warn, ui.RoleWarn
		}
		sc.Body = []ui.ScreenLine{
			{},
			{Left: join(text(ui.RoleText, "   "), text(ui.RoleMuted, "New folder   "), text(ui.RoleText, d.New))},
			{Left: join(text(ui.RoleText, "                "), text(role, mark), text(ui.RoleText, " "), text(ui.RoleSec, d.Check))},
			{},
		}
		narrow := width < 78
		if narrow {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleText, d.Counts+" are in"))},
				ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleText, "the current folder. Bring them along?"))})
		} else {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleText, d.Counts+" are in the current folder. Bring them along?"))})
		}
		sc.Body = append(sc.Body, ui.ScreenLine{})
		for i, c := range MoveChoices {
			line := text(ui.RoleText, c.Label)
			if !narrow {
				line = join(text(ui.RoleText, pad(c.Label, 36)), text(ui.RoleMuted, c.Note))
			}
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: i == cursor, Left: line})
		}
		if narrow && cursor >= 0 && cursor < len(MoveChoices) && MoveChoices[cursor].Note != "" {
			sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleMuted, MoveChoices[cursor].Note))})
		}
		return sc
	}
}
