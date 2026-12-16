package cli

import (
	"context"
	"sort"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fleet"
	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
	"github.com/Foohx/akam-fw/tools/assistant/internal/latest"
	"github.com/Foohx/akam-fw/tools/assistant/internal/prefs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testhook"
)

// The online check for a newer firmware (setting update_check): one request per camera model to the
// release source, at most once a day, in the background of the dashboard. It sends nothing about the
// user or the cameras (the address of the source and the model id in the path of the list). A failure is
// silent: the dashboard just keeps what it knew.

// newestFor turns the installed version and the newest release into what the screens compare: the newest
// version when it is newer than the installed one, the installed version itself when it is up to date,
// "" when the installed version is not a plain X.Y.Z (a development build) or nothing is known.
func newestFor(installed, newest string) string {
	if newest == "" {
		return ""
	}
	iv, ok := kit.ExtractVersion(installed)
	if !ok {
		return ""
	}
	cmp, ok := kit.CompareVersions(newest, iv)
	switch {
	case !ok:
		return ""
	case cmp > 0:
		return newest
	}
	return iv
}

// checkModels are the distinct model ids of the cameras (only valid ones are asked).
func checkModels(rows []fleet.Row) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rows {
		if r.Model != "" && kit.ValidModel(r.Model) && !seen[r.Model] {
			seen[r.Model] = true
			out = append(out, r.Model)
		}
	}
	sort.Strings(out)
	return out
}

// refreshLatest reads the newest release of each model when the cache is older than a day; true when
// the cache changed. Nothing is asked unless the setting is on, and never in a rehearsal.
func (a *App) refreshLatest(ctx context.Context, models []string) bool {
	if a.UI.Dry() || len(models) == 0 || a.assistantPrefs().UpdateCheck != prefs.UpdateOn {
		return false
	}
	base, ok := a.apiBase()
	if !ok {
		return false
	}
	now := time.Now().UTC()
	repo := a.repo()
	c := latest.Load(a.Cams.Base)
	if c.Fresh(now, repo, models) {
		return false
	}
	next := latest.Cache{Repo: repo, Checked: now, Models: models, Versions: map[string]string{}}
	if c.Repo == repo {
		for m, v := range c.Versions {
			next.Versions[m] = v
		}
	}
	got := false
	for _, m := range models {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		a.Log.Line("CMD latest firmware %s/repos/%s/releases (%s)", base, repo, m)
		rels, err := kit.ListReleases(cctx, a.Hooks.HTTP, base, repo, false, m)
		cancel()
		if ctx.Err() != nil {
			return false
		}
		if err == nil && len(rels) > 0 {
			next.Versions[m] = rels[0].Version
			got = true
		}
	}
	_ = got // a failed day is remembered too: the next try is tomorrow
	if err := latest.Save(a.Cams.Base, next); err != nil {
		a.Log.Line("latest cache: %v", err)
		return false
	}
	return true
}

// askUpdateCheck asks once, at the first open of the home screen, whether the assistant may look online
// for a newer firmware (the answer is kept in the setting update_check; an unanswered question is asked
// again next time). The default is No, like every question.
func (a *App) askUpdateCheck() {
	if testhook.Compiled && testhook.Env("AKAM_UPDATE_QUESTION") == "" {
		return // test builds do not ask unless a test wants the question
	}
	st := prefs.Store{Dir: a.Cams.Base, Dry: a.UI.Dry()}
	if st.Load().UpdateCheck != prefs.UpdateAsk || a.UI.Dry() || !a.UI.Interactive() {
		return
	}
	a.UI.Blank()
	a.UI.Bold("Look for a newer firmware?")
	a.UI.Say("  The assistant can ask " + a.repoText() + " once a day which firmware version is the newest, to show")
	a.UI.Say("  \"2.3.1 -> 2.4.0\" and \"update\" on the cameras. It sends one request and nothing about you or your cameras.")
	a.UI.Say("  You can change this at any time in the settings (s).")
	ok, err := a.UI.AskYN("  Look for new versions once a day?")
	if err != nil {
		return // no answer: asked again next time
	}
	v := prefs.UpdateOff
	if ok {
		v = prefs.UpdateOn
	}
	if err := st.Set(prefs.KeyUpdateCheck, v); err != nil {
		a.UI.Warn("could not save the answer: " + err.Error())
	}
}

// assistantPrefs are the settings of the assistant (poll, update check, colours).
func (a *App) assistantPrefs() prefs.Settings { return prefs.Store{Dir: a.Cams.Base}.Load() }
