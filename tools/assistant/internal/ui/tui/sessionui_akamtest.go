//go:build akamtest

package tui

import (
	"io"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// RunSession is the full-screen session on the given streams instead of the terminal: fn runs against
// the real session UI, the program reads its keys from in and draws on out (no alternate screen). It
// exists for tests of the flows, which must see the same ui.UI the terminal gives them (test builds
// only, -tags akamtest); the terminal path is (*UI).Session.
func RunSession(base ui.UI, in io.Reader, out io.Writer, fn func(ui.UI) error) error {
	_, _, err := runSession(theme(), base, nil, sessionOpts{in: in, out: out}, fn)
	return err
}
