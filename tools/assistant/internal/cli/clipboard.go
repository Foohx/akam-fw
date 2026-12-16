package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"
)

// Copying a short text (the RTSP link) to the clipboard: the system tool when there is one, else the
// terminal's own clipboard (OSC 52, which many terminals accept and some refuse, silently), else nothing:
// the caller shows the text anyway.

// clipboardTools are the tools tried, in order, for the OS.
func clipboardTools() [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "windows":
		return [][]string{{"clip"}}
	}
	return [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
}

// copyText copies s and says how ("clipboard tool", "terminal clipboard") or "" when it could not. s must
// be a short single line without a secret (a link without a password).
func (a *App) copyText(s string) string {
	if a.Hooks.Clipboard != nil {
		if a.Hooks.Clipboard(s) {
			return "clipboard"
		}
		return ""
	}
	if strings.ContainsAny(s, "\x00\r\n\x1b\x07") || len(s) > 512 {
		return ""
	}
	for _, t := range clipboardTools() {
		path, err := exec.LookPath(t[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(a.ctxOrBackground(), 3*time.Second)
		cmd := exec.CommandContext(ctx, path, t[1:]...)
		cmd.Stdin = bytes.NewReader([]byte(s))
		err = cmd.Run()
		cancel()
		if err == nil {
			return "clipboard tool (" + t[0] + ")"
		}
	}
	if f, ok := a.Streams.Err.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if _, err := f.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07"); err == nil {
			return "terminal clipboard (OSC 52)"
		}
	}
	return ""
}
