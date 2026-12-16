// Package screens builds the full-screen layouts of the Akam assistant (dashboard, first run, camera
// page, settings) as ui.Screen values: styled runs by role, laid out for a window width. It holds no
// colour and no glyph (the session theme decides both) and does no I/O, so every layout is a pure
// function of its data and can be checked by golden tests.
package screens

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// NarrowBelow is the width under which every camera takes two lines.
const NarrowBelow = 60

type (
	sp  = ui.Span
	row = []ui.Span
)

func w(s string) int { return utf8.RuneCountInString(s) }

func pad(s string, n int) string {
	if k := w(s); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Ago says how long ago in a few words ("3 hours ago", "12 days ago").
func Ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute", "minutes") + " ago"
	case d < 48*time.Hour:
		n := int(d / time.Hour)
		if d >= 24*time.Hour {
			return "1 day ago"
		}
		return plural(n, "hour", "hours") + " ago"
	case d < 60*24*time.Hour:
		return plural(int(d/(24*time.Hour)), "day", "days") + " ago"
	case d < 730*24*time.Hour:
		return plural(int(d/(30*24*time.Hour)), "month", "months") + " ago"
	}
	return plural(int(d/(365*24*time.Hour)), "year", "years") + " ago"
}

// Reach is whether a camera answers now.
type Reach int

const (
	ReachUnknown Reach = iota // not probed
	ReachChecking
	ReachOnline
	ReachOffline
)

// Camera is one camera of the dashboard.
type Camera struct {
	Name      string
	Model     string // short: "2K", "1080p", "" when not known
	ModelName string // "Rotatable 2K", "" when not known
	Address   string
	Version   string // the Akam version last seen, "" when unknown
	Original  bool   // still on its own firmware
	Latest    string // the newest version, "" when not known (update checks are off or not done)
	Reach     Reach
	RTTMs     int
	HasBackup bool
	Backup    time.Duration // age of the newest backup
	Backups   int
	// CanControl: the control screens exist for this camera (a 2K with an address).
	CanControl bool
}

// UpdateReady reports a known newer version.
func (c Camera) UpdateReady() bool {
	return !c.Original && c.Version != "" && c.Latest != "" && c.Latest != c.Version
}

// Status is the one word and glyph of a camera, by priority: offline, no backup, update, then fine.
func (c Camera) Status(g ui.ScreenGlyphs) (ui.Role, string) {
	switch {
	case c.Reach == ReachOffline:
		return ui.RoleMuted, g.Offline + " offline"
	case !c.HasBackup:
		return ui.RoleWarn, g.Warn + " no backup"
	case c.UpdateReady():
		return ui.RoleWarn, g.Up + " update"
	case c.Latest != "" && !c.Original:
		return ui.RoleOK, g.Tick + " up to date"
	case c.Original:
		return ui.RoleOK, g.Tick + " backed up"
	}
	return ui.RoleOK, g.Tick + " ready"
}

func (c Camera) dot(g ui.ScreenGlyphs) sp {
	switch c.Reach {
	case ReachOnline:
		return sp{Text: g.Online, Role: ui.RoleOK}
	case ReachOffline:
		return sp{Text: g.Offline, Role: ui.RoleMuted}
	}
	return sp{Text: g.Unknown, Role: ui.RoleMuted}
}

// VersionCell is "● 2.3.1 → 2.4.0": the dot, the installed version (or stock, or unknown), the newer one.
func (c Camera) versionCell(g ui.ScreenGlyphs) row {
	r := row{c.dot(g), sp{Text: " "}}
	switch {
	case c.Original:
		r = append(r, sp{Role: ui.RoleSec, Text: "stock"})
	case c.Version == "":
		r = append(r, sp{Role: ui.RoleMuted, Text: "unknown"})
	default:
		role := ui.RoleText
		if c.Reach == ReachOffline {
			role = ui.RoleMuted
		}
		r = append(r, sp{Role: role, Text: c.Version})
		if c.UpdateReady() {
			r = append(r, sp{Role: ui.RoleWarn, Text: " " + g.Arrow + " " + c.Latest})
		}
	}
	return r
}

func (c Camera) backupText() string {
	if !c.HasBackup {
		return "never"
	}
	return Ago(c.Backup)
}

func cellW(r row) int {
	n := 0
	for _, s := range r {
		n += w(s.Text)
	}
	return n
}

func padCell(r row, n int) row {
	if k := cellW(r); k < n {
		r = append(append(row{}, r...), sp{Text: strings.Repeat(" ", n-k)})
	}
	return r
}

func join(cells ...row) row {
	var out row
	for _, c := range cells {
		out = append(out, c...)
	}
	return out
}

func text(role ui.Role, s string) row { return row{sp{Role: role, Text: s}} }

// Dash is the data of the dashboard.
type Dash struct {
	Version string   // the assistant's version ("0.9")
	Folder  string   // where backups go, shown with ~
	Notes   []string // right of "Cameras": "checked 4 s ago", "latest 2K 2.4.0", "1080p 1.4.2"; joined with the dot
	Cameras []Camera
}

// Dashboard is screen 1: every camera on one line (two when the window is narrow).
func Dashboard(d Dash) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		cursor = min(max(cursor, 0), max(len(d.Cameras)-1, 0))
		if width < NarrowBelow {
			return dashNarrow(d, width, cursor, g)
		}
		sc := ui.Screen{
			Left:  text(ui.RoleMuted, "assistant "+d.Version),
			Right: join(text(ui.RoleMuted, "backups in "), text(ui.RoleText, d.Folder)),
			Keys: []ui.ScreenKey{{Key: "↑↓", Word: "move"}, {Key: "Enter", Word: "open"}, {Key: "u", Word: "update"},
				{Key: "b", Word: "backups"}, {Key: "n", Word: "new camera"}, {Key: "s", Word: "settings"}, {Key: "q", Word: "quit"}},
		}
		if g.Dot != "·" {
			sc.Keys[0].Key = "up/down"
		}
		right := strings.Join(d.Notes, " "+g.Dot+" ")
		sc.Body = append(sc.Body, ui.ScreenLine{
			Left:  join(text(ui.RoleText, " "), text(ui.RoleBold, "Cameras"), text(ui.RoleText, " "), text(ui.RoleMuted, fmt.Sprint(len(d.Cameras)))),
			Right: text(ui.RoleMuted, right),
		}, ui.ScreenLine{})
		cols := dashColumns(d, g, width)
		var hdr row
		for _, c := range cols {
			hdr = append(hdr, sp{Role: ui.RoleMuted, Text: pad(c.title, c.w)})
		}
		sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Left: hdr})
		for i, c := range d.Cameras {
			var line row
			for _, col := range cols {
				line = append(line, padCell(col.cell(c), col.w)...)
			}
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: i == cursor, Left: line})
		}
		if len(d.Cameras) > 0 {
			sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Box: summaryBox(d.Cameras[cursor], g)})
		}
		return sc
	}
}

type column struct {
	title string
	w     int
	cell  func(Camera) row
}

func dashColumns(d Dash, g ui.ScreenGlyphs, width int) []column {
	maxOf := func(title string, f func(Camera) int) int {
		n := w(title)
		for _, c := range d.Cameras {
			n = max(n, f(c))
		}
		return n
	}
	build := func(gap int, address, model bool) ([]column, int) {
		cols := []column{
			{"NAME", maxOf("NAME", func(c Camera) int { return w(c.Name) }) + gap, func(c Camera) row { return text(ui.RoleText, c.Name) }},
			{"VERSION", maxOf("VERSION", func(c Camera) int { return cellW(c.versionCell(g)) }) + gap, func(c Camera) row { return c.versionCell(g) }},
			{"LAST BACKUP", maxOf("LAST BACKUP", func(c Camera) int { return w(c.backupText()) }) + gap, func(c Camera) row {
				role := ui.RoleText
				if !c.HasBackup {
					role = ui.RoleWarn
				} else if c.Reach == ReachOffline {
					role = ui.RoleSec
				}
				return text(role, c.backupText())
			}},
			{"STATUS", maxOf("STATUS", func(c Camera) int { _, s := c.Status(g); return w(s) }) + gap, func(c Camera) row {
				r, s := c.Status(g)
				return text(r, s)
			}},
		}
		if model {
			cols = append(cols, column{"MODEL", maxOf("MODEL", func(c Camera) int { return w(c.Model) }) + gap, func(c Camera) row { return text(ui.RoleSec, c.Model) }})
		}
		if address {
			cols = append(cols, column{"ADDRESS", maxOf("ADDRESS", func(c Camera) int { return w(c.Address) }), func(c Camera) row { return text(ui.RoleSec, c.Address) }})
		}
		total := 3
		for _, c := range cols {
			total += c.w
		}
		return cols, total
	}
	for _, try := range []struct {
		gap          int
		address, mod bool
	}{{2, true, true}, {1, true, true}, {2, false, true}, {1, false, true}, {2, false, false}, {1, false, false}} {
		if cols, total := build(try.gap, try.address, try.mod); total <= width-1 {
			return cols
		}
	}
	cols, _ := build(1, false, false)
	return cols
}

// summaryBox is the box under the table: the selected camera in two lines.
func summaryBox(c Camera, g ui.ScreenGlyphs) *ui.ScreenBox {
	var facts []string
	if c.ModelName != "" {
		facts = append(facts, c.ModelName)
	}
	switch {
	case c.Original:
		facts = append(facts, "original firmware")
	case c.Version != "":
		facts = append(facts, "Akam "+c.Version)
	default:
		facts = append(facts, "version unknown")
	}
	if c.Address != "" {
		facts = append(facts, c.Address)
	}
	if c.Reach == ReachOnline && c.RTTMs >= 0 {
		facts = append(facts, fmt.Sprintf("answers in %d ms", c.RTTMs))
	}
	l1 := text(ui.RoleText, strings.Join(facts, " "+g.Dot+" "))
	var advice string
	switch {
	case c.Reach == ReachOffline:
		advice = "Not answering on the local network. Check its power and Wi-Fi, then press r."
	case c.Original && !c.HasBackup:
		advice = "Original firmware, no backup yet: back it up before installing Akam (b)."
	case c.Original:
		advice = "Original firmware, " + plural(c.Backups, "backup", "backups") + ", newest " + Ago(c.Backup) + ". Akam can be installed (n)."
	case c.UpdateReady():
		advice = "Akam " + c.Latest + " is ready: over SSH, no card. " + backupsText(c)
	case !c.HasBackup:
		advice = "No backup of this camera yet (b)."
	default:
		advice = backupsText(c)
	}
	return &ui.ScreenBox{Title: text(ui.RoleBold, c.Name), Role: ui.RoleDim, Lines: []ui.BoxLine{l1, text(ui.RoleSec, advice)}}
}

func backupsText(c Camera) string {
	if !c.HasBackup {
		return "No backup yet."
	}
	return plural(c.Backups, "backup", "backups") + ", newest " + Ago(c.Backup) + "."
}

func dashNarrow(d Dash, width, cursor int, g ui.ScreenGlyphs) ui.Screen {
	sc := ui.Screen{
		Left:  text(ui.RoleMuted, d.Version),
		Right: text(ui.RoleMuted, plural(len(d.Cameras), "camera", "cameras")),
		Keys:  []ui.ScreenKey{{Key: "↑↓", Word: "move"}, {Key: "Enter", Word: "open"}, {Key: "u", Word: "update"}, {Key: "?", Word: "keys"}},
	}
	if g.Dot != "·" {
		sc.Keys[0].Key = "up/down"
	}
	for i, c := range d.Cameras {
		sel := i == cursor
		st, stText := c.Status(g)
		name := text(ui.RoleText, c.Name)
		if c.Model != "" {
			name = join(name, text(ui.RoleText, "  "), text(ui.RoleMuted, c.Model))
		}
		bk := join(text(ui.RoleMuted, "backup "))
		if c.HasBackup {
			bk = join(bk, text(ui.RoleMuted, Ago(c.Backup)))
		} else {
			bk = join(bk, text(ui.RoleWarn, "never"))
		}
		sc.Body = append(sc.Body,
			ui.ScreenLine{Row: true, Sel: sel, Left: name, Right: text(st, stText)},
			ui.ScreenLine{Row: true, Sel: sel, Cont: sel, Left: c.versionCell(g), Right: bk})
	}
	return sc
}

// FirstRun is the data of screen 2.
type FirstRun struct {
	Version  string // the assistant's version
	Platform string // linux/amd64
	Folder   string
}

// FirstRunRows are the three starting points, in order; the flow uses the same order for its rows.
var FirstRunRows = []struct{ Key, Label, Note string }{
	{"n", "Set up a new camera", "backs up its flash, then installs Akam"},
	{"f", "Find cameras on my network", "cameras that already run Akam"},
	{"i", "Import a backup I already have", "a folder of partition dumps"},
}

// FirstRunScreen is screen 2: three ways to start, nothing else.
func FirstRunScreen(d FirstRun) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  text(ui.RoleMuted, "assistant "+d.Version),
			Right: text(ui.RoleMuted, d.Platform),
			Keys: []ui.ScreenKey{{Key: "↑↓", Word: "move"}, {Key: "Enter", Word: "choose"}, {Key: "s", Word: "settings"},
				{Key: "?", Word: "help"}, {Key: "q", Word: "quit"}},
		}
		if g.Dot != "·" {
			sc.Keys[0].Key = "up/down"
		}
		sc.Body = []ui.ScreenLine{
			{},
			{Left: join(text(ui.RoleText, "   "), text(ui.RoleBold, "Welcome."), text(ui.RoleSec, " Akam frees your camera from the cloud."))},
			{Left: join(text(ui.RoleText, "   "), text(ui.RoleSec, "No camera here yet. Where do you want to start?"))},
			{},
		}
		for i, r := range FirstRunRows {
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: i == cursor,
				Left: join(text(ui.RoleKey, pad(r.Key, 5)), text(ui.RoleText, pad(r.Label, 33)), text(ui.RoleMuted, r.Note))})
		}
		sc.Body = append(sc.Body, ui.ScreenLine{}, ui.ScreenLine{Left: join(
			text(ui.RoleText, "   "), text(ui.RoleMuted, "Backups will go to "), text(ui.RoleText, d.Folder),
			text(ui.RoleText, "   "), text(ui.RoleMuted, "press "), text(ui.RoleKey, "s"), text(ui.RoleMuted, " to change"))})
		return sc
	}
}

// Page is the data of the camera screen (screen 3).
type Page struct {
	Camera Camera
	Facts  []string // extra facts for the info line (up time, clock, Wi-Fi) when a live reading exists
	Rows   []PageRow
}

// PageRow is one line of the camera screen. Soon rows are shown muted and do nothing yet.
type PageRow struct {
	Label string
	Desc  row
	Key   string
	Soon  bool
}

// CameraPage is screen 3: the camera's facts on one line, then everything you can do with it.
func CameraPage(p Page) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		c := p.Camera
		sc := ui.Screen{
			Left: text(ui.RoleHere, c.Name),
			Keys: []ui.ScreenKey{{Key: "↑↓", Word: "move"}, {Key: "Enter", Word: "open"}, {Key: "Esc", Word: "back"}, {Key: "?", Word: "help"}},
		}
		if g.Dot != "·" {
			sc.Keys[0].Key = "up/down"
		}
		switch c.Reach {
		case ReachOnline:
			sc.Right = join(row{c.dot(g)}, text(ui.RoleText, " online"), text(ui.RoleMuted, fmt.Sprintf(" %d ms", c.RTTMs)))
		case ReachOffline:
			sc.Right = join(row{c.dot(g)}, text(ui.RoleMuted, " offline"))
		default:
			sc.Right = text(ui.RoleMuted, "not checked")
		}
		var info row
		sep := text(ui.RoleMuted, " "+g.Dot+" ")
		add := func(r row) {
			if len(info) > 0 {
				info = append(info, sep...)
			}
			info = append(info, r...)
		}
		if c.ModelName != "" {
			add(text(ui.RoleBold, c.ModelName))
		}
		if c.Address != "" {
			add(text(ui.RoleText, c.Address))
		}
		switch {
		case c.Original:
			add(text(ui.RoleText, "original firmware"))
		case c.Version != "":
			v := text(ui.RoleText, "Akam "+c.Version)
			if c.UpdateReady() {
				v = join(v, text(ui.RoleWarn, " "+g.Arrow+" "+c.Latest))
			}
			add(v)
		default:
			add(text(ui.RoleText, "version unknown"))
		}
		for _, f := range p.Facts {
			add(text(ui.RoleText, f))
		}
		sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), info)}, ui.ScreenLine{})
		labelW := 17
		for _, r := range p.Rows {
			labelW = max(labelW, w(r.Label)+1)
		}
		descW := min(54, max(width-3-labelW-4, 10))
		for i, r := range p.Rows {
			desc := r.Desc
			if r.Soon {
				desc = text(ui.RoleMuted, "coming soon")
			}
			key := row{}
			if r.Key != "" && !r.Soon {
				key = text(ui.RoleKey, r.Key)
			}
			label := text(ui.RoleText, pad(r.Label, labelW))
			if r.Soon {
				label = text(ui.RoleMuted, pad(r.Label, labelW))
			}
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: i == cursor, Left: join(label, padCell(desc, descW), key)})
		}
		return sc
	}
}

// Switch is a value that flips between choices: the current one in brackets.
func Switch(choices []string, cur int) row {
	var r row
	for i, c := range choices {
		if i > 0 {
			r = append(r, sp{Text: "  "})
		}
		if i == cur {
			r = append(r, sp{Role: ui.RoleBold, Text: "[" + c + "]"})
		} else {
			r = append(r, sp{Role: ui.RoleMuted, Text: c})
		}
	}
	return r
}

// SettingsRow is one setting of screen 10a.
type SettingsRow struct {
	Section string // a section title shown above this row when it starts a new section
	Label   string
	Value   row
	Note    string
}

// Settings is the data of the assistant settings screen.
type Settings struct {
	Version string
	Rows    []SettingsRow
}

// SettingsScreen is screen 10a: one list, label and value, in sections.
func SettingsScreen(s Settings) ui.Framer {
	return func(width, cursor int, g ui.ScreenGlyphs) ui.Screen {
		sc := ui.Screen{
			Left:  text(ui.RoleHere, "Settings"),
			Right: text(ui.RoleMuted, "assistant "+s.Version),
			Keys:  []ui.ScreenKey{{Key: "↑↓", Word: "move"}, {Key: "Enter", Word: "edit"}, {Key: "←→", Word: "switch"}, {Key: "Esc", Word: "back"}},
		}
		if g.Dot != "·" {
			sc.Keys[0].Key = "up/down"
			sc.Keys[2].Key = "left/right"
		}
		labelW, valW := 24, 27 // the mockup's columns; longer labels and values widen them
		for _, r := range s.Rows {
			labelW = max(labelW, w(r.Label)+2)
			valW = max(valW, cellW(r.Value)+2)
		}
		for i, r := range s.Rows {
			if r.Section != "" {
				sc.Body = append(sc.Body, ui.ScreenLine{Left: join(text(ui.RoleText, " "), text(ui.RoleMuted, r.Section))})
			}
			sc.Body = append(sc.Body, ui.ScreenLine{Row: true, Sel: i == cursor,
				Left: join(text(ui.RoleText, pad(r.Label, labelW)), padCell(r.Value, valW), text(ui.RoleSec, r.Note))})
		}
		return sc
	}
}
