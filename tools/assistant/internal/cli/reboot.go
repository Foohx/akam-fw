package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// The one reboot of the program (specs/installer.md, section 12): the reboot screen of the control
// screens (11c) restarts a camera over SSH after the user typed the word. Nothing else may restart a
// camera, and TestNeverReboots keeps that true:
//   - the reboot command exists as a string literal in sendReboot and nowhere else in the code that talks
//     to a camera;
//   - sendReboot is called only by rebootConfirmed, which is called only by rebootScreen (the screen 11c
//     flow), which checks the typed word itself and again here.
// The allow-list of remote.go still refuses the command: sendReboot does not go through it, by design.

// ErrNotConfirmed is returned when the typed word is not the word.
var ErrNotConfirmed = errors.New("the word was not typed: nothing was restarted")

// rebootConfirmed restarts the camera at ip when typed is the confirmation word. The command is written
// in the technical log.
func (a *App) rebootConfirmed(ip, typed string) error {
	if typed != screens.RebootWord {
		return ErrNotConfirmed
	}
	if a.UI.Dry() {
		return nil
	}
	a.Log.Line("REBOOT camera %s at %s (the user typed the confirmation word on screen 11c)", a.Cams.Name, ip)
	if a.Hooks.Reboot != nil { // tests
		return a.Hooks.Reboot(ip)
	}
	c, err := a.connect(ip, "cannot log in to the camera over SSH.", "check the camera address and the SSH key (run: "+Prog+" verify).")
	if err != nil {
		return err
	}
	defer c.Close()
	return a.sendReboot(c, ip)
}

// sendReboot is the only place that holds the reboot command. The connection drops as the camera goes
// down: that is the expected end, not a failure.
func (a *App) sendReboot(c rebootRunner, host string) error {
	ctx, cancel := context.WithTimeout(a.ctxOrBackground(), 10*time.Second)
	defer cancel()
	a.Log.Line("CMD ssh root@%s reboot", host)
	if _, err := c.Run(ctx, "reboot", nil); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("the restart command did not reach the camera: %w", err)
	}
	return nil
}

// rebootRunner is what sendReboot needs of an SSH client (tests give a fake one).
type rebootRunner interface {
	Run(ctx context.Context, cmd string, stdin io.Reader) (camssh.Result, error)
}
