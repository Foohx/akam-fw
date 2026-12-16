package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/changelog"
)

func seedChangeLog(t *testing.T, e *env) {
	t.Helper()
	l := changelog.Log{Dir: filepath.Join(e.state, "cameras", "salon")}
	now := time.Now().UTC()
	for i, c := range []changelog.Entry{
		{Setting: "image.brightness", From: "50", To: "62", Where: "Control"},
		{Setting: "led.mode", From: "auto", To: "off", Source: changelog.SrcOutside},
		{Setting: "net.wifi_psk", To: "never-shown-secret"},
	} {
		c.T = now.Add(-time.Duration(i) * time.Hour)
		if err := l.Record(c); err != nil {
			t.Fatal(err)
		}
	}
}

// The camera screen counts the week's changes and the outside ones, opens the log, the source filter
// cycles, and e exports what is shown without secrets.
func TestChangeLogScreenFromTheCameraScreen(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	seedChangeLog(t, e)
	dest := t.TempDir()
	ss, r := runScriptIn(t, e, dest+"\ncsv\n",
		keyRow{"enter", 0}, keyRow{"enter", 4}, keyRow{"tab", 0}, keyRow{"tab", 0}, keyRow{"tab", 0}, keyRow{"tab", 0}, keyRow{"tab", 0},
		keyRow{"e", 0}, keyRow{"esc", 0}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	frames := ss.allFrames()
	for _, want := range []string{"3 changes this week", "1 made outside the assistant", "Change log", "image.brightness", "50 → 62", "led.mode", "changed (value hidden)", "source: outside", "source: assistant"} {
		if !strings.Contains(frames, want) {
			t.Errorf("screens lack %q", want)
		}
	}
	if strings.Contains(frames, "never-shown-secret") {
		t.Error("a secret reached the screen")
	}
	b, err := os.ReadFile(filepath.Join(dest, "changes-salon.csv"))
	if err != nil {
		t.Fatalf("no export: %v", err)
	}
	if !strings.Contains(string(b), "image.brightness") || strings.Contains(string(b), "never-shown-secret") {
		t.Errorf("export:\n%s", b)
	}
}
