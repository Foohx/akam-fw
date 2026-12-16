package prefs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestDefaultsWithoutFile(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	got := s.Load()
	if got != Defaults() {
		t.Errorf("got %+v", got)
	}
	if !got.Poll || got.UpdateCheck != UpdateAsk || got.PollTimeout != 1500*time.Millisecond {
		t.Errorf("defaults: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, File)); err == nil {
		t.Error("loading must not create the file")
	}
}

func TestSetGetRoundTripAndKeepsOtherKeys(t *testing.T) {
	d := t.TempDir()
	s := Store{Dir: d}
	for k, v := range map[string]string{KeyPoll: "off", KeyPollTimeout: "800", KeyPollParallel: "3", KeyUpdateCheck: "yes", KeyColors: "Light"} {
		if err := s.Set(k, v); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	got := s.Load()
	if got.Poll || got.PollTimeout != 800*time.Millisecond || got.PollParallel != 3 || got.UpdateCheck != UpdateOn || got.Colors != "light" {
		t.Errorf("got %+v", got)
	}
	if v, _ := s.Get(KeyUpdateCheck); v != "on" {
		t.Errorf("get = %q", v)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(d, File)); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
	if err := s.Reset(KeyPoll); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); !got.Poll || got.PollParallel != 3 {
		t.Errorf("after reset: %+v", got)
	}
}

func TestSetRefusesBadValues(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for _, c := range [][2]string{
		{KeyPoll, "maybe"}, {KeyPollTimeout, "10"}, {KeyPollTimeout, "999999"}, {KeyPollTimeout, "x"},
		{KeyPollParallel, "0"}, {KeyPollParallel, "99"}, {KeyUpdateCheck, "sometimes"}, {KeyColors, "pink"}, {"nope", "1"},
		{KeyPoll, "on\npoll_timeout_ms=1"},
	} {
		if err := s.Set(c[0], c[1]); err == nil {
			t.Errorf("Set(%q,%q) accepted", c[0], c[1])
		}
	}
	if _, err := os.Stat(filepath.Join(s.Dir, File)); err == nil {
		t.Error("a refused value wrote the file")
	}
	if err := s.Reset("nope"); err == nil {
		t.Error("reset of an unknown key")
	}
}

func TestHandEditedFileIsClampedNotTrusted(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, File), []byte("poll=banana\ncolors=pink\npoll_timeout_ms=999999\npoll_parallel=-4\nupdate_check=zzz\n# c\nstray\n"), 0o600)
	got := Store{Dir: d}.Load()
	if !got.Poll || got.UpdateCheck != UpdateAsk || got.Colors != "auto" {
		t.Errorf("invalid values must fall back: %+v", got)
	}
	if got.PollTimeout != MaxPollTimeoutMS*time.Millisecond || got.PollParallel != MinPollParallel {
		t.Errorf("numbers must be clamped: %+v", got)
	}
}

func TestDryNeverWrites(t *testing.T) {
	d := t.TempDir()
	s := Store{Dir: d, Dry: true}
	if err := s.Set(KeyPoll, "off"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(KeyPoll, "bad"); err == nil {
		t.Error("a rehearsal still validates")
	}
	if es, _ := os.ReadDir(d); len(es) != 0 {
		t.Errorf("wrote %v", es)
	}
}

func TestUnknownKeysAreKept(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, File), []byte("future_key=1\n"), 0o600)
	s := Store{Dir: d}
	if err := s.Set(KeyPoll, "off"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, File))
	if string(b) != "future_key=1\npoll=off\n" {
		t.Errorf("file = %q", b)
	}
}
