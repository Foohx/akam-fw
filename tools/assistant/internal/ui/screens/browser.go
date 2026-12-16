package screens

import (
	"fmt"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// Screens 4, 5, 6a and 6b: the backup browser. Same rules as the other screens: roles, no colour, no
// glyph choice; the width decides which columns stay.

// crumbs is "a › b › c" with the last part in the "you are here" role; a leading "…" stands for the
// parts that do not fit.
func crumbs(g ui.ScreenGlyphs, parts ...string) row {
	var r row
	for i, p := range parts {
		if i > 0 {
			r = append(r, sp{Role: ui.RoleMuted, Text: " " + g.Chev + " "})
		}
		switch {
		case p == "…" || p == "...":
			r = append(r, sp{Role: ui.RoleMuted, Text: p})
		case i == len(parts)-1:
			r = append(r, sp{Role: ui.RoleHere, Text: p})
		default:
			r = append(r, sp{Role: ui.RoleBold, Text: p})
		}
	}
	return r
}

func keys(g ui.ScreenGlyphs, kv ...string) []ui.ScreenKey {
	var out []ui.ScreenKey
	for i := 0; i+1 < len(kv); i += 2 {
		k := kv[i]
		if g.Dot != "·" {
			k = strings.NewReplacer("↑↓", "up/down", "←→", "left/right").Replace(k)
		}
		out = append(out, ui.ScreenKey{Key: k, Word: kv[i+1]})
	}
	return out
}

// tcol is a table column; a bigger Prio is dropped first when the window is narrow (0 stays).
type tcol struct {
	Title string
	Prio  int
}

// table lays out a header and rows (cells are runs) in aligned columns, dropping the least important
// columns, then the gap, until the table fits width.
func table(width int, cols []tcol, rows [][]row) (ui.ScreenLine, []ui.ScreenLine, []int) {
	keep := make([]int, len(cols))
	for i := range keep {
		keep[i] = i
	}
	widths := func(idx []int, gap int) ([]int, int) {
		ws := make([]int, len(idx))
		total := 3
		for k, i := range idx {
			ws[k] = w(cols[i].Title)
			for _, r := range rows {
				if i < len(r) {
					ws[k] = max(ws[k], cellW(r[i]))
				}
			}
			if k < len(idx)-1 {
				ws[k] += gap
			}
			total += ws[k]
		}
		return ws, total
	}
	var ws []int
	for {
		fit := false
		for _, gap := range []int{3, 2} {
			var total int
			if ws, total = widths(keep, gap); total <= width-1 {
				fit = true
				break
			}
		}
		if fit {
			break
		}
		drop, best := -1, 0
		for k, i := range keep {
			if cols[i].Prio > best {
				drop, best = k, cols[i].Prio
			}
		}
		if drop < 0 {
			ws, _ = widths(keep, 1)
			break
		}
		keep = append(keep[:drop:drop], keep[drop+1:]...)
	}
	var hdr row
	for k, i := range keep {
		hdr = append(hdr, sp{Role: ui.RoleMuted, Text: pad(cols[i].Title, ws[k])})
	}
	var lines []ui.ScreenLine
	for _, r := range rows {
		var line row
		for k, i := range keep {
			var c row
			if i < len(r) {
				c = r[i]
			}
			if k < len(keep)-1 {
				c = padCell(c, ws[k])
			}
			line = append(line, c...)
		}
		lines = append(lines, ui.ScreenLine{Row: true, Left: line})
	}
	return ui.ScreenLine{Row: true, Left: hdr}, lines, keep
}

func markSel(lines []ui.ScreenLine, cursor int) {
	for i := range lines {
		lines[i].Sel = i == cursor
	}
}

// Integrity is the state of the checksums of a backup.
type Integrity int

const (
	IntPending Integrity = iota // not read yet
	IntOK                       // verified
	IntNoSums                   // no SHA256SUMS to check against
	IntFailed                   // a file differs, is missing or is short (Bad names it)
)

// look is the text and role of an integrity state, with the glyphs of the theme.
func (i Integrity) look(g ui.ScreenGlyphs, bad string) (ui.Role, string) {
	switch i {
	case IntOK:
		return ui.RoleOK, g.Tick + " verified"
	case IntNoSums:
		return ui.RoleWarn, g.Warn + " no checksums"
	case IntFailed:
		t := g.Err + " ERROR"
		if bad != "" {
			t += " " + bad
		}
		return ui.RoleErr, t
	}
	return ui.RoleMuted, "checking…"
}

// BackupRow is one backup of screen 4.
type BackupRow struct {
	Date, Firmware, Size, Source string
	Integrity                    Integrity
	Bad                          string // the file that failed
	Note                         string
}

// BackupList is the data of screen 4.
type BackupList struct {
	Camera string
	Folder string // shown with ~
	Total  string // "60 MB"
	Filter string // the filter word, "" when none
	Rows   []BackupRow
}

// BackupListScreen is screen 4: the backups of one camera, newest first.
func BackupListScreen(d BackupList) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  crumbs(g, d.Camera, "Backups"),
			Right: text(ui.RoleMuted, plural(len(d.Rows), "backup", "backups")+" "+g.Dot+" "+d.Total+filterText(d.Filter, g)),
			Keys:  keys(g, "Enter", "open", "n", "new backup", "v", "verify", "D", "delete…", "/", "filter", "Esc", "back"),
		}
		sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, "in "+d.Folder+" "+g.Dot+" read-only, never modified"))}, ui.ScreenLine{})
		if len(d.Rows) == 0 {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, "   "), text(ui.RoleSec, "No backup of "+d.Camera+" yet. Press "), text(ui.RoleKey, "n"), text(ui.RoleSec, " to make one now (read-only, it changes nothing on the camera)."))})
			return sc
		}
		var cells [][]row
		for _, r := range d.Rows {
			fw := text(ui.RoleText, r.Firmware)
			if r.Firmware == "unknown" {
				fw = text(ui.RoleMuted, r.Firmware)
			}
			role, it := r.Integrity.look(g, r.Bad)
			cells = append(cells, []row{text(ui.RoleText, r.Date), fw, text(ui.RoleText, r.Size), text(ui.RoleText, r.Source),
				text(role, it), text(ui.RoleSec, r.Note)})
		}
		hdr, lines, _ := table(width, []tcol{{"DATE", 0}, {"FIRMWARE", 2}, {"SIZE", 3}, {"SOURCE", 4}, {"INTEGRITY", 1}, {"NOTE", 5}}, cells)
		markSel(lines, min(cursor, len(lines)-1))
		sc.Body = append(sc.Body, hdr)
		sc.Body = append(sc.Body, lines...)
		return sc
	}
}

// PartRow is one partition of screen 5.
type PartRow struct {
	File, Name, Size, Type, SHA string
	Browse                      bool   // "browse ›"
	Note                        string // "export only"
	Detail                      string // shown under the table while this row is selected
}

// PartList is the data of screen 5.
type PartList struct {
	Camera, Date string
	Integrity    Integrity
	Bad          string
	Summary      string // "6 partitions · 16.0 MB · Akam 2.3.1 · taken over SSH"
	Rows         []PartRow
}

// PartListScreen is screen 5: the partitions of one backup.
func PartListScreen(d PartList) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  crumbs(g, d.Camera, "Backups", d.Date),
			Right: func() row { r, t := d.Integrity.look(g, d.Bad); return text(r, t) }(),
			Keys:  keys(g, "Enter", "browse", "e", "export partition", "v", "verify", "R", "restore…", "Esc", "back"),
		}
		sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, d.Summary))}, ui.ScreenLine{})
		var cells [][]row
		for _, r := range d.Rows {
			note := row{}
			switch {
			case r.Browse:
				note = text(ui.RoleBrand, "browse "+g.Chev)
			case r.Note != "":
				note = text(ui.RoleMuted, r.Note)
			}
			cells = append(cells, []row{text(ui.RoleText, r.File), text(ui.RoleText, r.Name), text(ui.RoleText, r.Size), text(ui.RoleSec, r.Type), text(ui.RoleSec, r.SHA), note})
		}
		hdr, lines, _ := table(width, []tcol{{"FILE", 0}, {"NAME", 3}, {"SIZE", 1}, {"TYPE", 2}, {"SHA-256", 4}, {"", 5}}, cells)
		cursor = min(max(cursor, 0), len(lines)-1)
		markSel(lines, cursor)
		sc.Body = append(sc.Body, hdr)
		sc.Body = append(sc.Body, lines...)
		if cursor >= 0 && cursor < len(d.Rows) && d.Rows[cursor].Detail != "" {
			sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleSec, d.Rows[cursor].Detail))})
		}
		return sc
	}
}

// EntryRow is one line of screen 6a.
type EntryRow struct {
	Name, Size, Mode string
	Warn             string // "! has secrets"
	Up               bool   // the "../" line
}

// Folder is the data of screen 6a.
type Folder struct {
	Path  []string // crumbs from the backup down to the folder
	Count string   // "7 items · read-only"
	Rows  []EntryRow
}

// FolderScreen is screen 6a: a folder of a squashfs partition.
func FolderScreen(d Folder) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  crumbs(g, trimCrumbs(d.Path, width-30)...),
			Right: text(ui.RoleMuted, d.Count),
			Keys:  keys(g, "↑↓", "move", "Enter", "open", "x", "extract", "Esc", "up"),
		}
		var cells [][]row
		for _, r := range d.Rows {
			var warn row
			if r.Warn != "" {
				warn = text(ui.RoleWarn, r.Warn)
			}
			if r.Up {
				cells = append(cells, []row{text(ui.RoleSec, r.Name), nil, nil, nil})
				continue
			}
			cells = append(cells, []row{text(ui.RoleText, r.Name), sizeCell(r.Size), text(ui.RoleSec, r.Mode), warn})
		}
		hdr, lines, _ := table(width, []tcol{{"NAME", 0}, {"SIZE", 2}, {"MODE", 3}, {"", 1}}, cells)
		markSel(lines, min(max(cursor, 0), len(lines)-1))
		sc.Body = append(sc.Body, hdr)
		sc.Body = append(sc.Body, lines...)
		return sc
	}
}

func sizeCell(s string) row {
	if s == "-" || s == "link" {
		return text(ui.RoleMuted, s)
	}
	return text(ui.RoleText, s)
}

// trimCrumbs keeps the end of the path when it is too long for max columns, with a leading "…".
func trimCrumbs(parts []string, max int) []string {
	total := 0
	for _, p := range parts {
		total += w(p) + 3
	}
	if total <= max || len(parts) <= 2 {
		return parts
	}
	out := parts
	for len(out) > 2 {
		out = out[1:]
		total = 3
		for _, p := range out {
			total += w(p) + 3
		}
		if total <= max {
			break
		}
	}
	return append([]string{"…"}, out...)
}

// Viewer is the data of screen 6b.
type Viewer struct {
	Path   []string
	Facts  string   // "188 B · text"
	Hidden bool     // secrets are hidden: the amber note and the "!" key
	Lines  []string // already cut and cleaned; secrets already hidden or shown by the flow
	Cut    string   // "first 256 bytes" or "first 5000 lines"
}

// ViewerScreen is screen 6b: a file. The cursor is the first line shown.
func ViewerScreen(d Viewer) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		right := text(ui.RoleMuted, d.Facts)
		if d.Hidden {
			right = join(right, text(ui.RoleMuted, " "+g.Dot+" "), text(ui.RoleWarn, "secrets hidden"))
		}
		ks := []string{"↑↓", "scroll", "x", "extract"}
		if d.Hidden {
			ks = append(ks, "!", "show secrets…")
		}
		ks = append(ks, "Esc", "back")
		sc := ui.Screen{Left: crumbs(g, trimCrumbs(d.Path, width-40)...), Right: right, Keys: keys(g, ks...)}
		numW := len(fmt.Sprint(len(d.Lines)))
		cursor = min(max(cursor, 0), max(len(d.Lines)-1, 0))
		for i := cursor; i < len(d.Lines); i++ {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, fmt.Sprintf("%*d", numW, i+1)), text(ui.RoleText, "  "), viewerText(d.Lines[i], d.Hidden))})
		}
		if d.Cut != "" {
			sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, "… only the "+d.Cut+" is shown"))})
		}
		return sc
	}
}

// viewerText marks the hidden values (a run of bullets) in the warning colour.
func viewerText(l string, hidden bool) row {
	if !hidden {
		return text(ui.RoleText, l)
	}
	rs := []rune(l)
	i := 0
	for i < len(rs) && rs[i] != '•' {
		i++
	}
	if i == len(rs) {
		return text(ui.RoleText, l)
	}
	j := i
	for j < len(rs) && rs[j] == '•' {
		j++
	}
	return join(text(ui.RoleText, string(rs[:i])), text(ui.RoleWarn, string(rs[i:j])), text(ui.RoleText, string(rs[j:])))
}

func filterText(f string, g ui.ScreenGlyphs) string {
	if f == "" {
		return ""
	}
	return " " + g.Dot + " filter: " + f
}
