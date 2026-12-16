package fleet

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/prefs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/state"
)

func world(t *testing.T) (*state.Cameras, string) {
	t.Helper()
	base := t.TempDir()
	c, err := state.InitCameras(base, "salon", false)
	if err != nil {
		t.Fatal(err)
	}
	mkCam := func(name, ip, kind, fw, model string) {
		st, err := state.Open(c.DirOf(name), false, nil)
		if err != nil {
			t.Fatal(err)
		}
		must := func(err error) {
			if err != nil {
				t.Fatal(err)
			}
		}
		must(state.RecordSeen(st, ip, "", fw, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)))
		if kind != "" {
			must(st.Set("camera_kind", kind))
		}
		if model != "" {
			must(st.Set("camera_model", model))
		}
	}
	mkCam("salon", "10.0.0.41", "akam", "2.3.1", "rot2k")
	mkCam("garage", "10.0.0.52", "akam", "", "")
	mkCam("cave", "10.0.0.60", "stock", "9.9", "")
	root := t.TempDir()
	d := filepath.Join(root, "Akam backups", "salon", "20261128")
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "mtd0.bin"), []byte("x"), 0o600)
	d = filepath.Join(root, "Akam backups", "salon", "20261114")
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "mtd0.bin"), []byte("x"), 0o600)
	return c, root
}

func TestLoadRows(t *testing.T) {
	c, root := world(t)
	rows := Load(c, root)
	by := map[string]Row{}
	for _, r := range rows {
		by[r.Name] = r
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	s := by["salon"]
	if s.IP != "10.0.0.41" || s.Model != "rot2k" || s.VersionLabel() != "2.3.1" || s.Reach != Unknown {
		t.Errorf("salon: %+v", s)
	}
	if !s.HasBackup || s.BackupCount != 2 || !s.LastBackup.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("salon backups: %+v", s)
	}
	age, ok := s.BackupAge(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	if !ok || age != 12*24*time.Hour {
		t.Errorf("age = %v %v", age, ok)
	}
	if g := by["garage"]; g.VersionLabel() != "unknown" || g.HasBackup {
		t.Errorf("garage: %+v", g)
	} else if _, ok := g.BackupAge(time.Now()); ok {
		t.Error("no backup, no age")
	}
	if cv := by["cave"]; cv.VersionLabel() != "original" || !cv.Original() || cv.Version != "" {
		t.Errorf("cave: %+v", cv)
	}
	if rows := Load(c, ""); rows[0].HasBackup {
		t.Error("no backup root, no lookup")
	}
}

func TestLocalAddr(t *testing.T) {
	for ip, want := range map[string]bool{
		"192." + "168.1.5": true, "10.0.0.1": true, "172.16.3.4": true, "127.0.0.1": true, "169.254.1.1": true,
		"fe80::1": true, "fd00::5": true, "::ffff:10.0.0.5": true,
		"8.8.8.8": false, "2001:db8::1": false, "camera.local": false, "": false, "10.0.0.5:22": false,
	} {
		if got := LocalAddr(ip); got != want {
			t.Errorf("LocalAddr(%q) = %v", ip, got)
		}
	}
}

type fakeConn struct{ net.Conn }

func (fakeConn) Close() error { return nil }

func TestProbeOnlineOfflineAndSkips(t *testing.T) {
	rows := []Row{{IP: "10.0.0.1"}, {IP: "10.0.0.2"}, {IP: "8.8.8.8"}, {IP: "cam.example"}, {IP: ""}}
	var dialed sync.Map
	dial := func(ctx context.Context, _, addr string) (net.Conn, error) {
		dialed.Store(addr, true)
		if addr == "10.0.0.1:554" { // SSH closed, RTSP answers
			return fakeConn{}, nil
		}
		return nil, errors.New("refused")
	}
	var got []Result
	for r := range Probe(context.Background(), rows, prefs.Defaults(), dial) {
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("results = %v", got)
	}
	for _, r := range got {
		Apply(rows, r)
	}
	if rows[0].Reach != Online || rows[1].Reach != Offline || rows[2].Reach != Unknown || rows[3].Reach != Unknown {
		t.Errorf("reach = %v %v %v %v", rows[0].Reach, rows[1].Reach, rows[2].Reach, rows[3].Reach)
	}
	dialed.Range(func(k, _ any) bool {
		if h, _, _ := net.SplitHostPort(k.(string)); h != "10.0.0.1" && h != "10.0.0.2" {
			t.Errorf("dialed a non-local address: %v", k)
		}
		return true
	})
	Apply(rows, Result{Index: 99}) // stale index: ignored
}

func TestProbeOffDoesNotDial(t *testing.T) {
	s := prefs.Defaults()
	s.Poll = false
	var n atomic.Int32
	ch := Probe(context.Background(), []Row{{IP: "10.0.0.1"}}, s, func(context.Context, string, string) (net.Conn, error) {
		n.Add(1)
		return nil, errors.New("x")
	})
	if _, open := <-ch; open || n.Load() != 0 {
		t.Errorf("probing off dialed %d times", n.Load())
	}
}

// A camera that never answers cannot hold the probe past its timeout, and Probe itself returns at once.
func TestProbeNeverBlocks(t *testing.T) {
	s := prefs.Defaults()
	s.PollTimeout = 100 * time.Millisecond
	s.PollParallel = 2
	var rows []Row
	for i := 0; i < 6; i++ {
		rows = append(rows, Row{IP: "10.0.0.9"})
	}
	var live, peak atomic.Int32
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		n := live.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		defer live.Add(-1)
		<-ctx.Done() // a black hole: only the timeout ends it
		return nil, ctx.Err()
	}
	t0 := time.Now()
	ch := Probe(context.Background(), rows, s, dial)
	if time.Since(t0) > 50*time.Millisecond {
		t.Errorf("Probe blocked for %v", time.Since(t0))
	}
	n := 0
	for r := range ch {
		if r.Reach != Offline {
			t.Errorf("reach %v", r.Reach)
		}
		n++
	}
	if n != 6 {
		t.Errorf("results = %d", n)
	}
	if peak.Load() > 2 {
		t.Errorf("parallelism %d exceeded the setting (2)", peak.Load())
	}
	// 6 cameras, 2 at once, 100 ms each, 2 ports tried within one budget: 3 rounds, never more than ~3 timeouts
	if d := time.Since(t0); d > 1500*time.Millisecond {
		t.Errorf("probe took %v", d)
	}
}

func TestProbeCancelledGivesNoVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 1)
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s := prefs.Defaults()
	s.PollTimeout = 5 * time.Second
	ch := Probe(ctx, []Row{{IP: "10.0.0.1"}}, s, dial)
	<-started
	cancel()
	select {
	case r, open := <-ch:
		if open {
			t.Errorf("a cancelled probe reported %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not end the probe")
	}
}
