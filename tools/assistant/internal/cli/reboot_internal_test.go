//go:build akamtest

package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
)

type fakeRunner struct{ err error }

func (f fakeRunner) Run(context.Context, string, io.Reader) (camssh.Result, error) {
	return camssh.Result{}, f.err
}

// A reboot command that could not be sent is an error, not a silent success.
func TestSendRebootReportsTheError(t *testing.T) {
	a := &App{}
	if err := a.sendReboot(fakeRunner{}, "192.0.2.1"); err != nil {
		t.Errorf("clean run: %v", err)
	}
	if err := a.sendReboot(fakeRunner{err: io.EOF}, "192.0.2.1"); err != nil {
		t.Errorf("the connection dropping is the expected end: %v", err)
	}
	boom := errors.New("session refused")
	if err := a.sendReboot(fakeRunner{err: boom}, "192.0.2.1"); !errors.Is(err, boom) {
		t.Errorf("error not reported: %v", err)
	}
}

// A camera whose SSH port never stops answering did not restart: no "back".
func TestWaitForCameraNeverDown(t *testing.T) {
	t.Setenv("AKAM_REBOOT_FAST", "1")
	a := &App{}
	a.Hooks.Discover.Dial = func(context.Context, string, string) (net.Conn, error) {
		c1, c2 := net.Pipe()
		c2.Close()
		return c1, nil
	}
	back, _, down := a.waitForCamera("192.0.2.1", func(time.Duration) {})
	if back || down {
		t.Errorf("back=%v wentDown=%v for a camera that never went down", back, down)
	}
}

// Down then up again: back.
func TestWaitForCameraDownThenUp(t *testing.T) {
	t.Setenv("AKAM_REBOOT_FAST", "1")
	a := &App{}
	n := 0
	a.Hooks.Discover.Dial = func(context.Context, string, string) (net.Conn, error) {
		n++
		if n >= 2 && n < 6 {
			return nil, errors.New("refused")
		}
		c1, c2 := net.Pipe()
		c2.Close()
		return c1, nil
	}
	back, _, down := a.waitForCamera("192.0.2.1", func(time.Duration) {})
	if !back || !down {
		t.Errorf("back=%v wentDown=%v", back, down)
	}
}
