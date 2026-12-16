package cli

// The release source: the GitHub release a download comes from (release-source, --repo). It lives in the
// assistant's user state, not in a camera's. Every download is checked against the SHA256SUMS of its release.

import (
	"fmt"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// repo is the release source of this run: --repo, else the one you saved (release-source), else the official one.
func (a *App) repo() string {
	if a.Opt.Repo != "" {
		return a.Opt.Repo
	}
	if s, err := kit.ReadSource(a.Cams.Base); err == nil && s != "" {
		return s
	}
	return kitRepo
}

func (a *App) repoOfficial() bool { return a.repo() == kitRepo }

// repoText is how every download message names its source.
func (a *App) repoText() string {
	if a.repoOfficial() {
		return a.repo() + " (the official source)"
	}
	return a.repo() + " (NOT the official source: its kits are only checked against the SHA256SUMS of that same release)"
}

// cmdReleaseSource is `release-source [show | owner/name | default]`.
func (a *App) cmdReleaseSource(args []string) error {
	if len(args) > 1 {
		return usageErr("akam: release-source takes one word: show, default, or owner/name")
	}
	word := "show"
	if len(args) == 1 {
		word = args[0]
	}
	switch {
	case word == "show":
		a.showReleaseSource()
		return nil
	case word == "default":
		if a.UI.Dry() {
			a.UI.Say("  WOULD go back to the official source " + kitRepo + ".")
			return nil
		}
		if err := kit.WriteSource(a.Cams.Base, ""); err != nil {
			return a.UI.Fail("cannot update the release source: "+ui.Sanitize(err.Error())+".", "")
		}
	case !kit.ValidRepo(word):
		return a.UI.Fail(fmt.Sprintf("'%s' is not a GitHub repository name.", ui.Sanitize(word)), "use owner/name, for example "+kitRepo+".")
	default:
		if a.UI.Dry() {
			a.UI.Say("  WOULD download releases from " + word + " from now on.")
			return nil
		}
		v := word
		if word == kitRepo {
			v = ""
		}
		if err := kit.WriteSource(a.Cams.Base, v); err != nil {
			return a.UI.Fail("cannot update the release source: "+ui.Sanitize(err.Error())+".", "")
		}
	}
	a.showReleaseSource()
	return nil
}

func (a *App) showReleaseSource() {
	a.UI.Say("  Release source: " + ui.Sanitize(a.repoText()))
	if a.Opt.Repo == "" {
		a.UI.Say("  (" + Prog + " release-source owner/name changes it; " + Prog + " release-source default goes back to the official one; --repo owner/name changes one run)")
	}
}

// checkRepoOption refuses a bad --repo (and a stray --name) before any command runs.
func (a *App) checkRepoOption(cmd string) error {
	if a.Opt.Repo == "" {
		return nil
	}
	switch cmd {
	case "get-kit", "update", "appfs-build", "releases", "prepare-2k-sd", "step":
	default:
		return usageErr("akam: --repo is for get-kit, update, appfs-build and releases (see " + Prog + " help)")
	}
	if !kit.ValidRepo(a.Opt.Repo) {
		return usageErr(fmt.Sprintf("akam: --repo must be a GitHub owner/name, for example %s", kitRepo))
	}
	return nil
}

// flowReleaseSource is the settings entry for the release source.
func (a *App) flowReleaseSource() {
	for {
		a.UI.Blank()
		a.UI.Bold("Release source")
		a.showReleaseSource()
		i, err := a.UI.Pick("What do you want to do?", []string{"Change the release source", "Back"})
		if err != nil || i == 1 {
			return
		}
		r, perr := a.UI.Prompt("  GitHub owner/name (default: the official source; empty: cancel):", "")
		if perr != nil || r == "" {
			continue
		}
		_ = a.cmdReleaseSource([]string{r})
	}
}

// repoShort is the source in a title: the name alone for the official one, the full warning for another.
func (a *App) repoShort() string {
	if a.repoOfficial() {
		return a.repo()
	}
	return a.repoText()
}
