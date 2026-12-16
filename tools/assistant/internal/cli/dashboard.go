package cli

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/assets"
	"github.com/Foohx/akam-fw/tools/assistant/internal/discover"
	"github.com/Foohx/akam-fw/tools/assistant/internal/fleet"
	"github.com/Foohx/akam-fw/tools/assistant/internal/latest"
	"github.com/Foohx/akam-fw/tools/assistant/internal/models"
	"github.com/Foohx/akam-fw/tools/assistant/internal/prefs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testhook"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// The home of the full-screen session: the dashboard of the cameras (one line each), the first-run
// screen, the camera screen and the assistant settings. The layouts are in internal/ui/screens; this
// file is the data they show and the actions the keys start. Every action is the flow the menu always
// ran (they work on the current camera, so the camera is made current first).
//
// Nothing here writes to a camera. The only network use is the optional probe of the cameras already
// known (a TCP connection to their SSH or RTSP port on a private address, bounded, in the background),
// which the setting "poll" turns off.

// pollDialer is how the probe dials: the discovery hook of the tests, else the system.
func (a *App) pollDialer() fleet.Dialer {
	if d := a.Hooks.Discover.Dial; d != nil {
		return func(ctx context.Context, network, addr string) (net.Conn, error) { return d(ctx, network, addr) }
	}
	return nil
}

// backupScanRoot is the folder that holds "Akam backups" (the one the next backup goes to); "" in the
// legacy test layout, which is not indexed.
func (a *App) backupScanRoot() string {
	if testhook.Env("AKAM_BACKUP_ROOT") != "" {
		return ""
	}
	return a.backupSuggest(time.Now()).Root
}

// modelShort is "2K" or "1080p" for a model id of the registry, "" when unknown.
func modelShort(id string) string {
	if id == "" {
		return ""
	}
	switch v, _ := modelFlag(id); v {
	case "2k":
		return "2K"
	case "1080p":
		return "1080p"
	}
	return ""
}

// camView is what the screens show of one camera row.
func camView(r fleet.Row, now time.Time, newest string) screens.Camera {
	c := screens.Camera{Name: ui.Sanitize(r.Name), Model: modelShort(r.Model), Address: ui.Sanitize(r.IP),
		Version: ui.Sanitize(r.Version), Original: r.Original(), HasBackup: r.HasBackup, Backups: r.BackupCount, RTTMs: int(r.RTT / time.Millisecond)}
	if m, ok := models.ByID(r.Model); ok {
		c.ModelName = m.Name
	}
	if !r.Original() {
		c.Latest = newestFor(r.Version, newest)
	}
	c.CanControl = modelShort(r.Model) == "2K" && r.IP != ""
	if d, ok := r.BackupAge(now); ok {
		c.Backup = d
	}
	switch r.Reach {
	case fleet.Online:
		c.Reach = screens.ReachOnline
	case fleet.Offline:
		c.Reach = screens.ReachOffline
	case fleet.Checking:
		c.Reach = screens.ReachChecking
	}
	return c
}

// known keeps the rows of cameras the assistant knows something about (a fresh install has an empty
// "default" camera, which is not one yet).
func known(rows []fleet.Row) []fleet.Row {
	var out []fleet.Row
	for _, r := range rows {
		if r.IP != "" || r.Kind != "" || r.HasBackup {
			out = append(out, r)
		}
	}
	return out
}

// dash is the home screen while it is on screen: the rows, and the probe that fills them in.
type dash struct {
	a  *App
	bd ui.Boarder

	mu        sync.Mutex
	rows      []fleet.Row
	probing   bool
	probedAt  time.Time
	pollTried bool // polling was on and at least one camera was probed
	cache     latest.Cache
}

// latestOf is the newest known version for the model of a row, when the online check is on.
func (d *dash) latestOf(r fleet.Row) string {
	if d.a.assistantPrefs().UpdateCheck != prefs.UpdateOn {
		return ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cache.For(d.a.repo(), r.Model)
}

// latestNotes are "latest 2K 2.4.0", "1080p 1.4.2" for the models of the cameras.
func (d *dash) latestNotes(rows []fleet.Row) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		v := d.latestOf(r)
		short := modelShort(r.Model)
		if v == "" || short == "" || seen[short] {
			continue
		}
		seen[short] = true
		n := short + " " + v
		if len(out) == 0 {
			n = "latest " + n
		}
		out = append(out, n)
	}
	return out
}

func (d *dash) reload() {
	root := d.a.backupScanRoot()
	all := fleet.Load(d.a.Cams, root, d.a.oldBackupRoots()...)
	for i := range all { // an address given on the command line (--ip) counts for the camera in use
		if all[i].Name == d.a.Cams.Name && all[i].IP == "" {
			all[i].IP = d.a.camAddr()
		}
	}
	rows := known(all)
	cache := latest.Load(d.a.Cams.Base)
	d.mu.Lock()
	d.cache = cache
	for i := range rows { // keep what the probe already found
		for _, o := range d.rows {
			if o.Name == rows[i].Name {
				rows[i].Reach, rows[i].RTT = o.Reach, o.RTT
			}
		}
	}
	d.rows = rows
	d.mu.Unlock()
}

func (d *dash) snapshot() []fleet.Row {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]fleet.Row(nil), d.rows...)
}

func (d *dash) names() []string {
	var out []string
	for _, r := range d.snapshot() {
		out = append(out, r.Name)
	}
	return out
}

func (d *dash) checkedNote() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.probing:
		return "checking the cameras"
	case d.pollTried:
		age := time.Since(d.probedAt)
		if age < 10*time.Second {
			return "checked just now"
		}
		return "checked " + screens.Ago(age)
	}
	return "not checked"
}

func (d *dash) folder() string {
	if r := d.a.backupScanRoot(); r != "" {
		return tilde(filepath.Join(r, "Akam backups"))
	}
	return ""
}

var dashKeys = []ui.BoardKey{{Key: "u"}, {Key: "b"}, {Key: "o"}, {Key: "n"}, {Key: "s"}, {Key: "q"}, {Key: "r"}, {Key: "f"}, {Key: "i"}, {Key: "g"}}

// board is the dashboard, or the first-run screen when no camera is known.
func (d *dash) board() ui.Board {
	rows := d.snapshot()
	now := time.Now()
	if len(rows) == 0 {
		b := ui.Board{
			Frame: screens.FirstRunScreen(screens.FirstRun{Version: d.a.Version, Platform: runtime.GOOS + "/" + runtime.GOARCH, Folder: d.folder()}),
			Keys:  []ui.BoardKey{{Key: "n"}, {Key: "f"}, {Key: "i"}, {Key: "s"}, {Key: "q"}},
			Help: []string{
				"n sets up a new camera (it backs up the flash first), f looks for cameras that already run Akam, i brings in a backup you already have.",
				"s opens the settings of the assistant, among them the folder where backups are kept.",
			},
		}
		for _, r := range screens.FirstRunRows {
			b.Rows = append(b.Rows, ui.BoardRow{ID: r.Key, Label: r.Label, Hot: r.Key})
		}
		return b
	}
	dd := screens.Dash{Version: d.a.Version, Folder: d.folder(), Notes: append([]string{d.checkedNote()}, d.latestNotes(rows)...)}
	b := ui.Board{Keys: dashKeys, Help: []string{
		"Enter opens the camera. u updates it, b opens its backups, o its options, n sets up a new camera, f finds cameras, i imports a backup.",
		"r checks the cameras again, s opens the settings of the assistant, g the saved configs and passwords, q quits.",
		"Checking the cameras only connects to the addresses already known, on your own network (setting: akam assistant-settings).",
	}}
	for _, r := range rows {
		dd.Cameras = append(dd.Cameras, camView(r, now, d.latestOf(r)))
		b.Rows = append(b.Rows, ui.BoardRow{ID: r.Name, Label: r.Name})
	}
	b.Frame = screens.Dashboard(dd)
	return b
}

func (d *dash) show() { d.bd.SetBoard(d.board()) }

// probe starts the bounded probe of the known cameras; the returned channel closes when it is over.
func (d *dash) probe(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	s := prefs.Store{Dir: d.a.Cams.Base}.Load()
	rows := d.snapshot()
	if !s.Poll || len(rows) == 0 {
		close(done)
		return done
	}
	ch := fleet.Probe(ctx, rows, s, d.a.pollDialer())
	d.mu.Lock()
	d.probing = true
	for i := range d.rows {
		if fleet.LocalAddr(d.rows[i].IP) {
			d.rows[i].Reach = fleet.Checking
		}
	}
	d.mu.Unlock()
	d.show()
	go func() {
		defer close(done)
		n := 0
		for r := range ch {
			n++
			d.mu.Lock()
			fleet.Apply(d.rows, r)
			d.mu.Unlock()
			d.show()
		}
		d.mu.Lock()
		d.probing = false
		d.probedAt = time.Now()
		d.pollTried = n > 0
		for i := range d.rows { // a camera whose answer never came (cancelled) goes back to unknown
			if d.rows[i].Reach == fleet.Checking {
				d.rows[i].Reach = fleet.Unknown
			}
		}
		d.mu.Unlock()
		d.show()
	}()
	return done
}

// refresh reads the newest firmware versions in the background when the online check is on and the
// cache is older than a day; the channel closes when it is over.
func (d *dash) refresh(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	models := checkModels(d.snapshot())
	go func() {
		defer close(done)
		if d.a.refreshLatest(ctx, models) {
			c := latest.Load(d.a.Cams.Base)
			d.mu.Lock()
			d.cache = c
			d.mu.Unlock()
			d.show()
		}
	}()
	return done
}

// cmdHomeSession is the home loop on a board: the dashboard of the cameras. The outcome of an action
// is on the result strip of the screen the user returns to; nothing waits for Enter.
func (a *App) cmdHomeSession(bd ui.Boarder) error {
	d := &dash{a: a, bd: bd}
	a.askUpdateCheck()
	for {
		a.refreshHeader()
		d.reload()
		d.show()
		outer := a.Ctx
		if outer == nil {
			outer = context.Background()
		}
		ctx, cancel := context.WithCancel(outer)
		done := d.probe(ctx)
		ldone := d.refresh(ctx)
		key, row, err := bd.BoardKey()
		cancel()
		<-done
		<-ldone
		if err != nil {
			return nil
		}
		names := d.names()
		cam := ""
		if row >= 0 && row < len(names) {
			cam = names[row]
		}
		if len(names) == 0 { // the first-run screen: Enter picks its rows
			if key == "enter" {
				key = screens.FirstRunRows[min(max(row, 0), len(screens.FirstRunRows)-1)].Key
			}
			if key == "u" || key == "b" || key == "o" || key == "r" {
				continue
			}
		}
		switch key {
		case "esc", "q":
			bd.CloseBoard()
			return nil
		case "r":
			d.mu.Lock()
			d.rows = nil // forget what the last probe found
			d.mu.Unlock()
		case "enter":
			if cam != "" {
				a.cameraScreen(bd, d, cam)
			}
		case "u":
			a.cameraAction(bd, cam, "update")
		case "b":
			if cam != "" {
				a.backupBrowser(bd, cam)
			}
		case "o":
			a.cameraAction(bd, cam, "options")
		case "n":
			a.homeScreenAction(bd, "Set up a new camera", "setup")
		case "f":
			a.homeScreenAction(bd, "Find cameras", "find")
		case "i":
			a.homeScreenAction(bd, "Import a backup", "import")
		case "g":
			a.homeScreenAction(bd, "Configs", "configs")
		case "s":
			a.settingsScreen(bd)
		}
	}
}

// homeScreenAction runs an action that is not about one camera of the list.
func (a *App) homeScreenAction(bd ui.Boarder, label, act string) {
	bd.CloseBoard()
	a.clearOutput()
	a.runScreen(label, func() error { return a.homeAction(act) })
}

// cameraAction makes the camera current, then runs one of the menu flows on it.
func (a *App) cameraAction(bd ui.Boarder, name, act string) {
	if name == "" {
		return
	}
	label := map[string]string{"update": "Update", "backup": "Backups", "options": "Options", "setup": "Install Akam",
		"passwords": "Passwords", "rename": "Rename or forget"}[act]
	if name != a.Cams.Name {
		if err := a.useCamera(name); err != nil {
			bd.CloseBoard()
			a.UI.Err("cannot open the camera " + ui.Sanitize(name) + ": " + err.Error())
			return
		}
	}
	bd.CloseBoard()
	a.clearOutput()
	a.runScreen(label, func() error {
		switch act {
		case "passwords":
			a.banner("Passwords and Wi-Fi kept on this computer")
			a.revealMenu()
			return nil
		case "rename":
			return a.renameOrForget()
		}
		return a.homeAction(act)
	})
}

// renameOrForget is the last row of the camera screen.
func (a *App) renameOrForget() error {
	name := a.Cams.Name
	i, err := a.UI.Pick("What do you want to do with "+ui.Sanitize(name)+"?", []string{"Rename it", "Forget its address and host key", "Back"})
	if err != nil || i == 2 {
		return nil
	}
	if i == 0 {
		nw, perr := a.UI.Prompt("  New name (lowercase letters, digits, '-'; empty: cancel):", "")
		if perr != nil || nw == "" {
			return nil
		}
		return a.cmdRenameCamera(nw)
	}
	k := discover.Known{Name: name, IP: a.camAddr()}
	a.forgetKnown(k)
	return nil
}

// ---------------------------------------------------------------- camera screen

func pageRows(r fleet.Row, c screens.Camera, changes, outside int) []screens.PageRow {
	t := func(s string) []ui.Span { return []ui.Span{ui.S(ui.RoleSec, s)} }
	upd := screens.PageRow{Label: "Update", Key: "u", Desc: t("Akam to Akam, over SSH, no card needed")}
	if c.Original {
		upd = screens.PageRow{Label: "Install Akam", Key: "u", Desc: t("first install: backs up the flash, then installs Akam")}
	} else if c.UpdateReady() {
		upd.Desc = t(c.Version + " → " + c.Latest + ", over SSH, no card needed")
	}
	bk := "none yet: press b to make one"
	if r.HasBackup {
		bk = fmt.Sprintf("%d backup%s, newest %s", r.BackupCount, map[bool]string{true: "", false: "s"}[r.BackupCount == 1], screens.Ago(c.Backup))
	}
	return []screens.PageRow{
		upd,
		{Label: "Backups", Key: "b", Desc: t(bk)},
		{Label: "Control", Key: "c", Soon: !c.CanControl, Desc: t("live state, quick settings, PTZ, RTSP link, reboot")},
		{Label: "Options", Key: "o", Desc: t("every setting: LED, picture, video, audio, network")},
		{Label: "Change log", Key: "l", Desc: logDesc(changes, outside)},
		{Label: "Passwords", Desc: t("kept on this computer, hidden until you ask")},
		{Label: "Rename or forget"},
	}
}

var pageActs = []string{"update", "backup", "control", "options", "log", "passwords", "rename"}
var pageHot = []string{"u", "b", "c", "o", "l", "", ""}

// cameraScreen is screen 3 for one camera; Esc returns to the dashboard.
func (a *App) cameraScreen(bd ui.Boarder, d *dash, name string) {
	for {
		var row fleet.Row
		found := false
		for _, r := range d.snapshot() {
			if r.Name == name {
				row, found = r, true
			}
		}
		if !found {
			return
		}
		c := camView(row, time.Now(), d.latestOf(row))
		nCh, nOut := a.changeSummary(name)
		pr := pageRows(row, c, nCh, nOut)
		b := ui.Board{Frame: screens.CameraPage(screens.Page{Camera: c, Rows: pr}),
			Help: []string{"u updates this camera, b opens its backups, c controls it (Rotatable 2K), o opens its options, l shows its change log.",
				"Passwords shows what is kept on this computer, only when you ask. Esc goes back to the cameras."}}
		for i, p := range pr {
			b.Rows = append(b.Rows, ui.BoardRow{ID: p.Label, Label: p.Label, Hot: pageHot[i]})
		}
		bd.SetBoard(b)
		key, idx, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		if key != "enter" || idx < 0 || idx >= len(pageActs) || pageActs[idx] == "" {
			continue
		}
		act := pageActs[idx]
		if act == "backup" {
			a.backupBrowser(bd, name)
			d.reload()
			continue
		}
		if act == "log" {
			a.changeLogScreen(bd, name)
			continue
		}
		if act == "control" {
			if !c.CanControl {
				continue
			}
			a.controlScreen(bd, d, name)
			d.reload()
			continue
		}
		if act == "update" && c.Original {
			act = "setup"
		}
		a.cameraAction(bd, name, act)
		name = a.Cams.Name // a rename changed it
		d.reload()
	}
}

// ---------------------------------------------------------------- assistant settings

var colourChoices = []string{"auto", "dark", "light", "none"}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

// settingsView is screen 10a with the current values.
func (a *App) settingsView(note string) screens.Settings {
	s := prefs.Store{Dir: a.Cams.Base}.Load()
	txt := func(r ui.Role, v string) []ui.Span { return []ui.Span{ui.S(r, v)} }
	sug := a.backupSuggest(time.Now())
	where := "local disk"
	if sug.Cloud != "" {
		where = "inside " + ui.Sanitize(sug.Cloud) + ": copied to the cloud"
	}
	free := ""
	if sug.Free >= 0 {
		free = fmt.Sprintf("%d GB free, ", sug.Free/1e9)
	}
	poll := 1
	if s.Poll {
		poll = 0
	}
	upd := map[string]int{prefs.UpdateOn: 0, prefs.UpdateOff: 1, prefs.UpdateAsk: -1}[s.UpdateCheck]
	updNote := "one request to the source"
	if s.UpdateCheck == prefs.UpdateAsk {
		updNote = "not decided: nothing is checked"
	}
	src := "official"
	if !a.repoOfficial() {
		src = ui.Sanitize(a.repo())
	}
	return screens.Settings{Version: a.Version, Rows: []screens.SettingsRow{
		{Section: "BACKUPS", Label: "Backup folder", Value: txt(ui.RoleText, tilde(filepath.Join(sug.Root, "Akam backups"))), Note: free + where},
		{Section: "NETWORK", Label: "Check cameras on open", Value: screens.Switch([]string{"on", "off"}, poll),
			Note: fmt.Sprintf("local network, %.1f s each", s.PollTimeout.Seconds())},
		{Label: "Look for new versions", Value: screens.Switch([]string{"daily", "off"}, upd), Note: updNote},
		{Label: "Release source", Value: txt(ui.RoleText, src), Note: "GitHub releases"},
		{Section: "DISPLAY", Label: "Colours", Value: screens.Switch(colourChoices, indexOf(colourChoices, s.Colors)), Note: note},
		{Section: "THIS COMPUTER", Label: "Check this computer", Value: txt(ui.RoleMuted, "›"), Note: "what works, what is not"},
		{Label: "State folder", Value: txt(ui.RoleText, tilde(a.Cams.Base)), Note: "read-only"},
		{Label: "Licences", Value: txt(ui.RoleMuted, "›")},
	}}
}

// settingsScreen is screen 10a. Enter or the arrows flip a switch (it is saved at once); Enter on a
// row that opens something opens it.
func (a *App) settingsScreen(bd ui.Boarder) {
	st := prefs.Store{Dir: a.Cams.Base, Dry: a.UI.Dry()}
	note := ""
	for {
		b := ui.Board{Frame: screens.SettingsScreen(a.settingsView(note)),
			Keys: []ui.BoardKey{{Key: "left"}, {Key: "right"}},
			Help: []string{"Enter edits a line, the left and right arrows flip a switch; it is saved at once.",
				"Checking the cameras only connects to the addresses already known, on your own network. Looking for new versions asks the release source once a day, only when it is on."}}
		for i := 0; i < 8; i++ {
			b.Rows = append(b.Rows, ui.BoardRow{ID: fmt.Sprint(i)})
		}
		bd.SetBoard(b)
		key, row, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		cur := prefs.Store{Dir: a.Cams.Base}.Load()
		step := 1
		if key == "left" {
			step = -1
		}
		flip := func(k string, choices []string, at int) {
			if at < 0 {
				at = 0
				if step < 0 {
					at = len(choices) - 1
				}
			} else {
				at = (at + step + len(choices)) % len(choices)
			}
			if err := st.Set(k, choices[at]); err != nil {
				a.UI.Err(err.Error())
			}
		}
		switch row {
		case 0:
			if key == "enter" {
				a.moveBackupFolder(bd)
			}
		case 1:
			at := 1
			if cur.Poll {
				at = 0
			}
			flip(prefs.KeyPoll, []string{"on", "off"}, at)
		case 2:
			at := map[string]int{prefs.UpdateOn: 0, prefs.UpdateOff: 1, prefs.UpdateAsk: -1}[cur.UpdateCheck]
			flip(prefs.KeyUpdateCheck, []string{prefs.UpdateOn, prefs.UpdateOff}, at)
		case 3:
			if key == "enter" {
				bd.CloseBoard()
				a.clearOutput()
				a.runScreen("Release source", func() error { a.flowReleaseSource(); return nil })
			}
		case 4:
			flip(prefs.KeyColors, colourChoices, indexOf(colourChoices, cur.Colors))
			note = "applies the next time you start"
		case 5:
			if key == "enter" {
				bd.CloseBoard()
				a.clearOutput()
				a.runScreen("Check this computer", a.cmdDoctor)
			}
		case 7:
			if key == "enter" {
				bd.CloseBoard()
				a.clearOutput()
				a.runScreen("Licences", func() error { fmt.Fprint(a.out(), assets.Licenses()); return nil })
			}
		}
	}
}

// logDesc is the line of the Change log row: "3 changes this week, 1 made outside the assistant".
func logDesc(changes, outside int) []ui.Span {
	if changes == 0 {
		return []ui.Span{ui.S(ui.RoleSec, "no change this week")}
	}
	r := []ui.Span{ui.S(ui.RoleSec, fmt.Sprintf("%d change%s this week", changes, map[bool]string{true: "", false: "s"}[changes == 1]))}
	if outside > 0 {
		r = append(r, ui.S(ui.RoleSec, ", "), ui.S(ui.RoleWarn, fmt.Sprintf("%d made outside the assistant", outside)))
	}
	return r
}
