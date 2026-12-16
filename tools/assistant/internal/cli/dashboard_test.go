package cli_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/cli"
	"github.com/Foohx/akam-fw/tools/assistant/internal/state"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

var testGlyphs = ui.ScreenGlyphs{Online: "●", Offline: "○", Unknown: "◌", Up: "▲", Arrow: "→", Dot: "·", Chev: "›", Tick: "✓", Warn: "!", Err: "✗"}

// frameText is the text of a board's screen at 100 columns.
func frameText(b ui.Board) string {
	if b.Frame == nil {
		return ""
	}
	sc := b.Frame(100, 0, testGlyphs)
	var sb strings.Builder
	add := func(sp []ui.Span) {
		for _, s := range sp {
			sb.WriteString(s.Text)
		}
		sb.WriteString("\n")
	}
	add(sc.Left)
	add(sc.Right)
	for _, l := range sc.Body {
		add(l.Left)
		add(l.Right)
		if l.Box != nil {
			add(l.Box.Title)
			for _, bl := range l.Box.Lines {
				add(bl)
			}
		}
	}
	return sb.String()
}

func (s *boardSession) allFrames() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sb strings.Builder
	for _, b := range s.boards {
		sb.WriteString(frameText(b))
	}
	return sb.String()
}

// With the probe on, opening the home connects to the known cameras and nothing else: the address of
// the camera on SSH or RTSP, no scan, no other host. The answer reaches the screen.
func TestDashboardProbesKnownCamerasOnly(t *testing.T) {
	e := newEnv(t)
	e.setPoll(true)
	e.fakeLAN("192.0.2.99")
	var mu sync.Mutex
	var dialed []string
	e.disc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		if addr == "127.0.0.1:22" {
			c, _ := net.Pipe()
			return c, nil
		}
		return nil, errors.New("closed")
	}
	bs := &boardSession{keys: []string{"esc"}}
	// the key arrives after the probe has answered, as a person's would
	bs.beforeKey = func() { time.Sleep(400 * time.Millisecond) }
	expectRC(t, runBoard(t, e, bs, ""), 0)
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) == 0 {
		t.Fatal("the known camera was not probed")
	}
	for _, a := range dialed {
		if !strings.HasPrefix(a, "127.0.0.1:") {
			t.Errorf("dialled %s: only the known camera may be probed", a)
		}
	}
	if !strings.Contains(bs.allFrames(), "answers in") {
		t.Errorf("the answer of the camera never reached the dashboard:\n%s", bs.allFrames())
	}
}

// The setting turns the probe off for good: nothing is dialled and the screen says it was not checked.
func TestDashboardPollOffDialsNothing(t *testing.T) {
	e := newEnv(t)
	e.setPoll(false)
	dials := 0
	var mu sync.Mutex
	e.disc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dials++
		mu.Unlock()
		return nil, errors.New("closed")
	}
	bs := &boardSession{keys: []string{"esc"}}
	expectRC(t, runBoard(t, e, bs, ""), 0)
	mu.Lock()
	defer mu.Unlock()
	if dials != 0 {
		t.Errorf("%d dials with the probe off", dials)
	}
	if !strings.Contains(bs.allFrames(), "not checked") {
		t.Errorf("the dashboard does not say it was not checked:\n%s", bs.allFrames())
	}
}

// A camera that never answers does not block the home: the keys work at once, and a hung connection
// is cancelled when the user leaves.
func TestDashboardProbeNeverBlocks(t *testing.T) {
	e := newEnv(t)
	e.setPoll(true)
	e.disc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	bs := &boardSession{keys: []string{"esc"}}
	done := make(chan result, 1)
	go func() { done <- runBoard(t, e, bs, "") }()
	select {
	case r := <-done:
		expectRC(t, r, 0)
	case <-time.After(10 * time.Second):
		t.Fatal("the home waited for a camera that does not answer")
	}
}

// The age of the newest backup and the version last seen are on the dashboard; a camera whose version
// is not known is shown as unknown (screens tests).
func TestDashboardShowsBackupAgeAndVersion(t *testing.T) {
	e := newEnv(t)
	e.rememberCamera("salon", "127.0.0.1")
	d := filepath.Join(e.akamBackups(), "salon", "20200102")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "mtd0.bin"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bs := &boardSession{keys: []string{"esc"}}
	expectRC(t, runBoard(t, e, bs, ""), 0)
	got := bs.allFrames()
	if !strings.Contains(got, "years ago") || !strings.Contains(got, "b30-old") {
		t.Errorf("dashboard:\n%s", got)
	}
}

// ---- scripted keys with their rows ----

type keyRow struct {
	key string
	row int
}

type scriptSession struct {
	*boardSession
	seq   []keyRow
	delay time.Duration // the user takes a moment before each key (background work gets its turn)
}

func (s *scriptSession) BoardKey() (string, int, error) {
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.seq) == 0 {
		return "", -1, ui.ErrNoInput
	}
	k := s.seq[0]
	s.seq = s.seq[1:]
	return k.key, k.row, nil
}

type scriptOuter struct {
	*ui.Plain
	s *scriptSession
}

func (o scriptOuter) Session(fn func(ui.UI) error) error { return fn(o.s) }

func runScript(t *testing.T, e *env, seq ...keyRow) (*scriptSession, result) {
	t.Helper()
	t.Setenv("AKAM_FORCE_TTY", "1")
	ss := &scriptSession{seq: seq}
	h := e.hooks()
	h.UI = func(o *cli.Options, st cli.Streams, log *state.Log, secrets *state.Secrets, dry bool) ui.UI {
		p := cli.NewPlainUI(o, st, log, secrets, dry)
		ss.boardSession = &boardSession{Plain: p}
		return scriptOuter{p, ss}
	}
	return ss, runWith(e, h, "\n", append(e.base(), "--camera", "salon")...)
}

// The settings screen: the arrows flip the switches and each flip is saved at once; Esc leaves.
func TestSettingsScreenFlipsAndSaves(t *testing.T) {
	e := newEnv(t)
	e.setPoll(true)
	ss, r := runScript(t, e, keyRow{"s", 0}, keyRow{"left", 1}, keyRow{"right", 2}, keyRow{"right", 4}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	b, _ := os.ReadFile(filepath.Join(e.state, "settings"))
	for _, want := range []string{"poll=off", "update_check=on", "colors=dark"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("settings file lacks %q:\n%s", want, b)
		}
	}
	frames := ss.allFrames()
	for _, want := range []string{"Backup folder", "Check cameras on open", "Look for new versions", "not decided", "Colours", "State folder"} {
		if !strings.Contains(frames, want) {
			t.Errorf("settings screen lacks %q", want)
		}
	}
}

// The camera screen: its rows and keys, Control and the change log are shown as coming soon and do
// nothing, and Esc goes back to the dashboard. (The change log row opens screen 9.)
func TestCameraScreenRowsAndSoon(t *testing.T) {
	e := newEnv(t)
	ss, r := runScript(t, e, keyRow{"enter", 0}, keyRow{"enter", 2}, keyRow{"esc", 0}, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if ss.clears != 0 {
		t.Errorf("a coming-soon row started an action (%d)", ss.clears)
	}
	var page ui.Board
	for _, b := range ss.boards {
		if len(b.Rows) == 7 {
			page = b
		}
	}
	if len(page.Rows) != 7 {
		t.Fatalf("no camera screen among %d boards", len(ss.boards))
	}
	var hot []string
	for _, row := range page.Rows {
		hot = append(hot, row.Hot)
	}
	if strings.Join(hot, ",") != "u,b,c,o,l,," {
		t.Errorf("hot keys: %v", hot)
	}
	txt := frameText(page)
	for _, want := range []string{"salon", "Update", "Backups", "Control", "coming soon", "Options", "Change log", "Passwords", "Rename or forget"} {
		if !strings.Contains(txt, want) {
			t.Errorf("camera screen lacks %q:\n%s", want, txt)
		}
	}
}
