package screens

import (
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

var uni = ui.ScreenGlyphs{Online: "●", Offline: "○", Unknown: "◌", Up: "▲", Arrow: "→", Dot: "·", Chev: "›", Tick: "✓", Warn: "!", Err: "✗"}

func TestAgo(t *testing.T) {
	h := time.Hour
	for d, want := range map[time.Duration]string{
		10 * time.Second: "just now", time.Minute: "1 minute ago", 5 * time.Minute: "5 minutes ago", 3 * h: "3 hours ago",
		h: "1 hour ago", 30 * h: "1 day ago", 49 * h: "2 days ago", 12 * 24 * h: "12 days ago", 90 * 24 * h: "3 months ago", 800 * 24 * h: "2 years ago",
	} {
		if got := Ago(d); got != want {
			t.Errorf("Ago(%v) = %q, want %q", d, got, want)
		}
	}
}

// One status word per camera, by priority: offline, no backup, update, then fine.
func TestStatusPriority(t *testing.T) {
	bk := func(c Camera) Camera { c.HasBackup = true; return c }
	for name, tc := range map[string]struct {
		c    Camera
		want string
	}{
		"offline beats everything":  {Camera{Reach: ReachOffline, Version: "1", Latest: "2"}, "○ offline"},
		"no backup beats update":    {Camera{Version: "1", Latest: "2"}, "! no backup"},
		"update":                    {bk(Camera{Version: "1", Latest: "2"}), "▲ update"},
		"up to date":                {bk(Camera{Version: "2", Latest: "2"}), "✓ up to date"},
		"latest not known":          {bk(Camera{Version: "2"}), "✓ ready"},
		"original, backed up":       {bk(Camera{Original: true}), "✓ backed up"},
		"original, no backup":       {Camera{Original: true}, "! no backup"},
		"not probed is not offline": {bk(Camera{Version: "2", Reach: ReachUnknown}), "✓ ready"},
	} {
		if _, got := tc.c.Status(uni); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if (Camera{Original: true, Version: "1", Latest: "2"}).UpdateReady() {
		t.Error("a camera on its own firmware is not 'updatable'")
	}
}

// The version column says "unknown" rather than nothing, and stock for the original firmware.
func TestVersionCell(t *testing.T) {
	text := func(c Camera) string {
		s := ""
		for _, x := range c.versionCell(uni) {
			s += x.Text
		}
		return s
	}
	if got := text(Camera{Reach: ReachUnknown}); got != "◌ unknown" {
		t.Errorf("unknown: %q", got)
	}
	if got := text(Camera{Original: true, Reach: ReachOnline}); got != "● stock" {
		t.Errorf("stock: %q", got)
	}
	if got := text(Camera{Version: "2.3.1", Latest: "2.4.0", Reach: ReachOnline}); got != "● 2.3.1 → 2.4.0" {
		t.Errorf("update: %q", got)
	}
}
