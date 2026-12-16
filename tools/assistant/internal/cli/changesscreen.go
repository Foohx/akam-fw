package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/changelog"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// The change log screen (screen 9) of one camera: newest first, filtered by setting and by source,
// exported as CSV or JSON. It only reads the log.

var changeSources = []string{"", changelog.SrcAssistant, changelog.SrcInstall, changelog.SrcSD, changelog.SrcOutside}

func sourceWord(e changelog.Entry) string {
	switch e.Source {
	case changelog.SrcAssistant:
		w := "by the assistant"
		if e.Where != "" {
			w += ", from " + e.Where
		}
		return w
	case changelog.SrcInstall:
		return "by the install"
	case changelog.SrcSD:
		return "from the SD card"
	case changelog.SrcOutside:
		return "not made by the assistant, noticed by it"
	}
	return e.Source
}

// changeRows are the log entries as the screen shows them.
func changeRows(es []changelog.Entry) []screens.ChangeRow {
	var out []screens.ChangeRow
	for _, e := range es {
		t := e.T.Local()
		out = append(out, screens.ChangeRow{When: t.Format("Jan 02 15:04"), Setting: ui.Sanitize(e.Setting), From: ui.Sanitize(e.From), To: ui.Sanitize(e.To),
			Hidden: e.Secret, Source: ui.Sanitize(e.Source), Outside: e.Source == changelog.SrcOutside,
			Detail: t.Format("Jan 02 2006, 15:04:05") + " · " + sourceWord(e)})
	}
	return out
}

// changeSummary is the line of the camera screen: "3 changes this week, 1 made outside the assistant".
func (a *App) changeSummary(cam string) (all, outside int) {
	for _, e := range changelog.Since(changelog.Log{Dir: a.Cams.DirOf(cam)}.Read(), time.Now().AddDate(0, 0, -7)) {
		all++
		if e.Source == changelog.SrcOutside {
			outside++
		}
	}
	return
}

// changeLogScreen is screen 9; Esc returns.
func (a *App) changeLogScreen(bd ui.Boarder, cam string) {
	setting, srcIdx := "", 0
	for {
		es := changelog.Filter(changelog.Log{Dir: a.Cams.DirOf(cam)}.Read(), setting, changeSources[srcIdx])
		d := screens.ChangeLog{Camera: ui.Sanitize(cam), Source: orStr(changeSources[srcIdx], "all"), Filter: setting, Rows: changeRows(es)}
		b := ui.Board{Frame: screens.ChangeLogScreen(d), Keys: []ui.BoardKey{{Key: "/"}, {Key: "tab"}, {Key: "e"}},
			Help: []string{"/ filters by setting, Tab cycles the source (assistant, install, sd card, outside), e exports what is shown as CSV or JSON.",
				"A password or key only ever shows as changed. Outside changes (Home Assistant, the API, the button) are noticed the next time the assistant reads the camera; their time is when they were noticed."}}
		for i := range es {
			b.Rows = append(b.Rows, ui.BoardRow{ID: fmt.Sprint(i)})
		}
		bd.SetBoard(b)
		key, _, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		switch key {
		case "tab":
			srcIdx = (srcIdx + 1) % len(changeSources)
		case "/":
			a.boardAction(bd, "Filter", func() error {
				v, err := a.UI.Prompt("  Show only settings that contain (empty: all):", "")
				if err == nil {
					setting = strings.TrimSpace(v)
				}
				return nil
			})
		case "e":
			a.boardAction(bd, "Export the change log", func() error { return a.exportChanges(cam, es) })
		}
	}
}

func (a *App) exportChanges(cam string, es []changelog.Entry) error {
	if len(es) == 0 {
		a.UI.Say("  Nothing to export.")
		return nil
	}
	dir, err := a.askFolder("export the change log to")
	if err != nil || dir == "" {
		return nil
	}
	f, err := a.UI.Prompt("  Format, csv or json:", "csv")
	if err != nil {
		return nil
	}
	f = strings.ToLower(strings.TrimSpace(f))
	if f != "csv" && f != "json" {
		return a.UI.Fail("the format is csv or json.", "nothing was written.")
	}
	name := "changes-" + cam + "." + f
	var out *os.File
	for i := 1; i < 100; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("changes-%s-%d.%s", cam, i, f)
		}
		out, err = os.OpenFile(filepath.Join(dir, n), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			name = n
			break
		}
		if !os.IsExist(err) {
			return a.UI.Fail("cannot write there: "+err.Error(), "choose another folder.")
		}
	}
	if out == nil {
		return a.UI.Fail("too many exports with that name.", "choose another folder.")
	}
	var werr error
	if f == "csv" {
		werr = changelog.WriteCSV(out, es)
	} else {
		werr = changelog.WriteJSON(out, es)
	}
	if cerr := out.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return a.UI.Fail("the export failed: "+werr.Error(), "")
	}
	a.UI.Good("  Exported " + fmt.Sprint(len(es)) + " entries to " + ui.Sanitize(tilde(filepath.Join(dir, name))) + ".")
	return nil
}
