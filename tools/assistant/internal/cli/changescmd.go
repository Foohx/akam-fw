package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/changelog"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// parseSince reads --since: a date (2026-12-01), a time (2026-12-01T10:00:00Z) or a span (7d, 12h).
func parseSince(v string, now time.Time) (time.Time, error) {
	if n := len(v); n > 1 && (v[n-1] == 'd' || v[n-1] == 'h') {
		var k int
		if _, err := fmt.Sscanf(v[:n-1], "%d", &k); err == nil && k >= 0 && fmt.Sprint(k) == v[:n-1] {
			if v[n-1] == 'd' {
				return now.AddDate(0, 0, -k), nil
			}
			return now.Add(-time.Duration(k) * time.Hour), nil
		}
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("--since is a date (2026-12-01) or a span (7d, 12h)")
}

// cmdChanges is `changes [--setting S] [--source S] [--since D] [--format text|json|csv]`: the change log
// of the camera in use (--camera NAME for another). It only reads.
func (a *App) cmdChanges(args []string) error {
	if len(args) > 0 {
		return usageErr("akam: changes takes --setting S, --source S, --since D and --format text|json|csv")
	}
	setting, source, since, format := a.Opt.ChSetting, a.Opt.ChSource, a.Opt.ChSince, a.Opt.ChFormat
	if format == "" {
		format = "text"
	}
	if format != "text" && format != "json" && format != "csv" {
		return usageErr("akam: changes --format is text, json or csv")
	}
	es := changelog.Filter(a.changeLog().Read(), setting, source)
	if since != "" {
		t, err := parseSince(since, time.Now())
		if err != nil {
			return usageErr("akam: changes " + err.Error())
		}
		es = changelog.Since(es, t)
	}
	out := a.out()
	switch format {
	case "json":
		return changelog.WriteJSON(out, es)
	case "csv":
		return changelog.WriteCSV(out, es)
	}
	if len(es) == 0 {
		a.UI.Say("  No change recorded for " + ui.Sanitize(a.Cams.Name) + ".")
		return nil
	}
	for _, e := range es {
		who := e.Source
		if e.Source == changelog.SrcOutside {
			who = "! outside"
		}
		fmt.Fprintf(out, "%s  %-24s %-28s %s\n", e.T.Local().Format("Jan 02 15:04"), e.Setting, strings.TrimSpace(e.Change("->")), who)
	}
	return nil
}
