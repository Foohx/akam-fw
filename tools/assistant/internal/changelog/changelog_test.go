package changelog

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newLog(t *testing.T) (Log, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 10, 14, 3, 22, 0, time.UTC)
	return Log{Dir: t.TempDir(), Now: func() time.Time { return now }}, &now
}

func TestRecordReadNewestFirst(t *testing.T) {
	l, now := newLog(t)
	for i, v := range []string{"50", "62", "70"} {
		*now = now.Add(time.Minute)
		if err := l.Record(Entry{Setting: "image.brightness", To: v, Where: "Control"}); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	es := l.Read()
	if len(es) != 3 || es[0].To != "70" || es[2].To != "50" {
		t.Fatalf("entries: %+v", es)
	}
	if es[0].Source != SrcAssistant || es[0].Where != "Control" {
		t.Errorf("defaults: %+v", es[0])
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(l.Dir, File)); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
}

// The first contact takes a snapshot; after that a write fills its From from what was last known.
func TestFromComesFromTheSnapshot(t *testing.T) {
	l, _ := newLog(t)
	if found, err := l.Observe(map[string]string{"image.brightness": "50", "led.mode": "auto"}); err != nil || len(found) != 0 {
		t.Fatalf("first contact: %v %v", found, err)
	}
	if err := l.Record(Entry{Setting: "image.brightness", To: "62"}); err != nil {
		t.Fatal(err)
	}
	e := l.Read()[0]
	if e.From != "50" || e.To != "62" || e.Change("→") != "50 → 62" {
		t.Errorf("entry: %+v", e)
	}
	// what the assistant wrote is not an outside change at the next contact
	if found, _ := l.Observe(map[string]string{"image.brightness": "62", "led.mode": "auto"}); len(found) != 0 {
		t.Errorf("own write flagged as outside: %v", found)
	}
}

func TestOutsideChangesAreFoundOnce(t *testing.T) {
	l, now := newLog(t)
	l.Observe(map[string]string{"led.mode": "auto", "net.wifi_psk": "aaa"})
	*now = now.Add(time.Hour)
	found, err := l.Observe(map[string]string{"led.mode": "off", "net.wifi_psk": "bbb", "new.setting": "1"})
	if err != nil || len(found) != 2 {
		t.Fatalf("found %v %v", found, err)
	}
	for _, e := range found {
		if e.Source != SrcOutside || !e.T.Equal(*now) {
			t.Errorf("entry: %+v", e)
		}
		if e.Setting == "net.wifi_psk" && (!e.Secret || e.From != "" || e.To != "") {
			t.Errorf("a secret kept a value: %+v", e)
		}
		if e.Setting == "led.mode" && (e.From != "auto" || e.To != "off") {
			t.Errorf("led: %+v", e)
		}
	}
	if again, _ := l.Observe(map[string]string{"led.mode": "off", "net.wifi_psk": "bbb", "new.setting": "1"}); len(again) != 0 {
		t.Errorf("the same change found twice: %v", again)
	}
	if n := len(l.Read()); n != 2 {
		t.Errorf("log has %d entries", n)
	}
}

// A secret never reaches the file or the snapshot.
func TestSecretsNeverReachTheFiles(t *testing.T) {
	l, _ := newLog(t)
	l.Observe(map[string]string{"net.wifi_psk": "old-secret-value"})
	l.Record(Entry{Setting: "net.wifi_psk", From: "old-secret-value", To: "hunter2-new"})
	l.Record(Entry{Setting: "security.rtsp_auth", To: "hunter2-new"})
	l.Observe(map[string]string{"security.rtsp_auth": "other-secret", "net.wifi_psk": "third-secret"})
	for _, n := range []string{File, Snapshot} {
		b, _ := os.ReadFile(filepath.Join(l.Dir, n))
		for _, s := range []string{"old-secret", "hunter2", "other-secret", "third-secret"} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s holds %q:\n%s", n, s, b)
			}
		}
	}
	es := l.Read()
	if len(es) < 2 || es[0].Change("→") != "changed (value hidden)" {
		t.Errorf("entries: %+v", es)
	}
	// a hand-edited line with a secret value is hidden when read
	os.WriteFile(filepath.Join(l.Dir, File), []byte(`{"t":"2026-12-10T10:00:00Z","setting":"net.wifi_psk","from":"a","to":"b","source":"assistant"}`+"\n"), 0o600)
	if e := l.Read()[0]; e.From != "" || e.To != "" || !e.Secret {
		t.Errorf("secret read back: %+v", e)
	}
}

func TestRotation(t *testing.T) {
	l, now := newLog(t)
	big := strings.Repeat("x", 100)
	for i := 0; i < 3000; i++ {
		*now = now.Add(time.Second)
		if err := l.Record(Entry{Setting: "s." + big[:50], To: big}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(l.Dir, File+".1")); err != nil {
		t.Fatal("not rotated")
	}
	if fi, _ := os.Stat(filepath.Join(l.Dir, File)); fi.Size() > RotateAt+1024 {
		t.Errorf("log of %d bytes", fi.Size())
	}
	es := l.Read()
	if len(es) == 0 || !es[0].T.After(es[len(es)-1].T) {
		t.Error("order after rotation")
	}
}

func TestCorruptLinesAndTruncatedFileAreTolerated(t *testing.T) {
	l, _ := newLog(t)
	os.WriteFile(filepath.Join(l.Dir, File), []byte("not json\n{\"t\":\"2026-12-10T10:00:00Z\",\"setting\":\"a\",\"to\":\"1\",\"source\":\"assistant\"}\n{\"t\":\"2026-12-1"), 0o600)
	os.WriteFile(filepath.Join(l.Dir, Snapshot), []byte("{broken"), 0o600)
	if es := l.Read(); len(es) != 1 || es[0].Setting != "a" {
		t.Errorf("entries: %+v", es)
	}
	if found, err := l.Observe(map[string]string{"a": "2"}); err != nil || len(found) != 0 {
		t.Errorf("a broken snapshot must act as a first contact: %v %v", found, err)
	}
	if err := l.Record(Entry{Setting: "a", To: "3"}); err != nil {
		t.Error(err)
	}
}

func TestDryWritesNothing(t *testing.T) {
	l, _ := newLog(t)
	l.Dry = true
	if err := l.Record(Entry{Setting: "a", To: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Observe(map[string]string{"a": "1"}); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(l.Dir); len(es) != 0 {
		t.Errorf("wrote %v", es)
	}
}

func TestFilterAndExport(t *testing.T) {
	l, now := newLog(t)
	l.Record(Entry{Setting: "image.brightness", To: "62"})
	*now = now.Add(time.Minute)
	l.Record(Entry{Setting: "led.mode", To: "=SUM(A1)", Source: SrcInstall})
	es := l.Read()
	if got := Filter(es, "LED", ""); len(got) != 1 || got[0].Setting != "led.mode" {
		t.Errorf("filter setting: %v", got)
	}
	if got := Filter(es, "", SrcInstall); len(got) != 1 {
		t.Errorf("filter source: %v", got)
	}
	if got := Since(es, now.Add(-30*time.Second)); len(got) != 1 {
		t.Errorf("since: %v", got)
	}
	var b bytes.Buffer
	if err := WriteCSV(&b, es); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.String(), "time,setting,from,to,source,where\n") || strings.Contains(b.String(), ",=SUM") || !strings.Contains(b.String(), "'=SUM(A1)") {
		t.Errorf("csv:\n%s", b.String())
	}
	b.Reset()
	WriteJSON(&b, es)
	if !strings.HasPrefix(b.String(), "[\n") || !strings.HasSuffix(b.String(), "]\n") {
		t.Errorf("json:\n%s", b.String())
	}
	b.Reset()
	WriteJSON(&b, nil)
	if b.String() != "[]\n" {
		t.Errorf("empty json %q", b.String())
	}
}

func TestControlCharactersAreDropped(t *testing.T) {
	l, _ := newLog(t)
	l.Record(Entry{Setting: "led.mode\n", To: "of\x1b[2Jf"})
	if e := l.Read()[0]; strings.ContainsAny(e.To+e.Setting, "\x1b\n") {
		t.Errorf("entry: %+v", e)
	}
}

// What was sent and what the camera reads back are the same value written differently: no outside change.
func TestEquivalentWritingsAreNotOutsideChanges(t *testing.T) {
	l, _ := newLog(t)
	for _, c := range []struct{ sent, read string }{
		{"on", "1"}, {"true", "1"}, {"off", "0"}, {"False", "0"}, {" 5 ", "5"}, {"05", "5"}, {"1.0", "1"}, {"a  b", "a b"}, {"yes", "on"},
	} {
		set := "s." + strings.ReplaceAll(c.sent, " ", "_")
		if err := l.Record(Entry{Setting: set, To: c.sent, Source: SrcAssistant}); err != nil {
			t.Fatal(err)
		}
		if found, err := l.Observe(map[string]string{set: c.read}); err != nil || len(found) != 0 {
			t.Errorf("sent %q, read %q: %v %v", c.sent, c.read, found, err)
		}
	}
	// a real difference still shows
	l.Record(Entry{Setting: "led.mode", To: "on", Source: SrcAssistant})
	if found, _ := l.Observe(map[string]string{"led.mode": "0"}); len(found) != 1 {
		t.Errorf("on -> 0 must be an outside change: %v", found)
	}
	// a secret with stray spaces is the same secret
	l.Record(Entry{Setting: "net.wifi_psk", To: "abc", Source: SrcAssistant})
	if found, _ := l.Observe(map[string]string{"net.wifi_psk": "abc "}); len(found) != 0 {
		t.Errorf("secret trimmed: %v", found)
	}
}
