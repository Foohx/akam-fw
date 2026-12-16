package cli

import (
	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/camopt"
	"github.com/Foohx/akam-fw/tools/assistant/internal/changelog"
)

// The change log of a camera (internal/changelog): every setting the assistant sends to a camera and
// the camera accepts is written down here, with where it was made from. The funnels are camopt.Apply
// (every option form, config apply, install), ctlSet (the ctl commands) and report2K (the 2K API).
// A secret is recorded as "changed" without a value; nothing is written in a rehearsal.

// changeLog is the log of the current camera.
func (a *App) changeLog() changelog.Log {
	return changelog.Log{Dir: a.Cams.DirOf(a.Cams.Name), Dry: a.UI.Dry() || a.Opt.DryRun}
}

// recordChange writes one accepted change; a failure to write the log never fails the change itself.
func (a *App) recordChange(setting, to string) {
	src := a.changeSource
	if src == "" {
		src = changelog.SrcAssistant
	}
	if err := a.changeLog().Record(changelog.Entry{Setting: setting, To: to, Source: src, Where: a.changeWhere}); err != nil && a.Log != nil {
		a.Log.Line("change log: %v", err)
	}
}

// applyOpts is camopt.Apply that also records the changes the camera accepted.
func (a *App) applyOpts(c *camssh.Client, changes []camopt.Change) ([]camopt.Result, error) {
	res, err := camopt.Apply(a.exchanger(c), changes)
	for _, r := range res {
		if r.OK {
			a.recordChange(r.ID, r.Value)
		}
	}
	return res, err
}

// withChangeSource runs fn with the source and the screen the changes come from ("install", "Options").
func (a *App) withChangeSource(src, where string, fn func() error) error {
	oldS, oldW := a.changeSource, a.changeWhere
	a.changeSource, a.changeWhere = src, where
	defer func() { a.changeSource, a.changeWhere = oldS, oldW }()
	return fn()
}

// observeSettings compares what the camera reports with the snapshot of the change log: a value that
// moved without the assistant is logged as "outside". Called wherever the settings are read.
func (a *App) observeSettings(cur map[string]string) {
	if len(cur) == 0 {
		return
	}
	if _, err := a.changeLog().Observe(cur); err != nil && a.Log != nil {
		a.Log.Line("change log: %v", err)
	}
}
