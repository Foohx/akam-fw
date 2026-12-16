package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/kit/kittest"
)

// cameraOn090 is salon, on Akam 0.9.0 with the model of the test kit, and a backup folder entry.
func cameraOn090(t *testing.T, e *env) {
	t.Helper()
	e.rememberCamera("salon", "127.0.0.1")
	p := filepath.Join(e.state, "cameras", "salon", "state")
	b, _ := os.ReadFile(p)
	s := strings.ReplaceAll(string(b), "b30-old", "0.9.0") + "camera_model=" + kittest.DefaultModel + "\n"
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	makeBrowsableBackup(t, e, "20261128")
}

func setUpdateCheck(t *testing.T, e *env, v string) {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(e.state, "settings"))
	if err := os.WriteFile(filepath.Join(e.state, "settings"), append(b, []byte("update_check="+v+"\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With the online check on, the dashboard reads the newest release once, shows "0.9.0 → 1.0.0" and the
// update status, and does not ask again the same day.
func TestDashboardShowsTheNewestVersionAndAsksOnceADay(t *testing.T) {
	e := newEnv(t)
	api := newFwAPI(t, relList(relJSON("v1.0.0", false, false)))
	useAPI(t, e, api)
	cameraOn090(t, e)
	setUpdateCheck(t, e, "on")
	ss, r := runScriptSlow(t, e, "", 600*time.Millisecond, keyRow{"esc", 0})
	expectRC(t, r, 0)
	frames := ss.allFrames()
	for _, want := range []string{"0.9.0", "→ 1.0.0", "▲ update", "latest"} {
		if !strings.Contains(frames, want) {
			t.Errorf("dashboard lacks %q:\n%s", want, frames)
		}
	}
	if api.listHits == 0 {
		t.Fatal("the release list was never asked")
	}
	before := api.listHits
	b, err := os.ReadFile(filepath.Join(e.state, "latest.json"))
	if err != nil || !strings.Contains(string(b), `"1.0.0"`) {
		t.Fatalf("cache: %v %s", err, b)
	}
	// the second open the same day uses the cache: no request
	ss, r = runScriptIn(t, e, "", keyRow{"esc", 0})
	expectRC(t, r, 0)
	if api.listHits != before {
		t.Errorf("asked again the same day: %d -> %d", before, api.listHits)
	}
	if !strings.Contains(ss.allFrames(), "→ 1.0.0") {
		t.Error("the cached version is not shown")
	}
}

// With the check off or undecided nothing is asked and no arrow shows, whatever the cache holds.
func TestDashboardNeverAsksWithoutYes(t *testing.T) {
	for _, v := range []string{"off", "ask"} {
		t.Run(v, func(t *testing.T) {
			e := newEnv(t)
			api := newFwAPI(t, relList(relJSON("v1.0.0", false, false)))
			useAPI(t, e, api)
			cameraOn090(t, e)
			setUpdateCheck(t, e, v)
			if err := os.WriteFile(filepath.Join(e.state, "latest.json"), []byte(`{"repo":"Foohx/akam-fw","checked":"2099-01-01T00:00:00Z","versions":{"`+kittest.DefaultModel+`":"1.0.0"}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			ss, r := runScriptIn(t, e, "", keyRow{"esc", 0})
			expectRC(t, r, 0)
			if api.listHits != 0 {
				t.Errorf("%d requests with the check %s", api.listHits, v)
			}
			if strings.Contains(ss.allFrames(), "→ 1.0.0") || strings.Contains(ss.allFrames(), "▲ update") {
				t.Error("an update arrow is shown with the check " + v)
			}
		})
	}
}

// A failing source is silent: no error on the dashboard, the day is remembered.
func TestDashboardLatestFailureIsSilent(t *testing.T) {
	e := newEnv(t)
	api := newFwAPI(t, nil)
	api.listCode = 500
	useAPI(t, e, api)
	cameraOn090(t, e)
	setUpdateCheck(t, e, "on")
	_, r := runScriptSlow(t, e, "", 600*time.Millisecond, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if strings.Contains(r.out+r.err, "ERROR") {
		t.Errorf("error shown:\n%s%s", r.out, r.err)
	}
	if api.listHits == 0 {
		t.Fatal("the release list was never asked")
	}
	// the failed day is remembered: coming back to the dashboard does not ask again
	before := api.listHits
	_, r = runScriptSlow(t, e, "", 600*time.Millisecond, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if api.listHits != before {
		t.Errorf("asked again after a failure the same day: %d -> %d", before, api.listHits)
	}
}

// A model with no release yet is remembered too: one request a day, not one per visit.
func TestDashboardNoReleaseIsAskedOnceADay(t *testing.T) {
	e := newEnv(t)
	api := newFwAPI(t, relList())
	useAPI(t, e, api)
	cameraOn090(t, e)
	setUpdateCheck(t, e, "on")
	_, r := runScriptSlow(t, e, "", 600*time.Millisecond, keyRow{"esc", 0})
	expectRC(t, r, 0)
	before := api.listHits
	if before == 0 {
		t.Fatal("the release list was never asked")
	}
	_, r = runScriptSlow(t, e, "", 600*time.Millisecond, keyRow{"esc", 0})
	expectRC(t, r, 0)
	if api.listHits != before {
		t.Errorf("asked again for a model with no release: %d -> %d", before, api.listHits)
	}
}

// The first open asks once (default No), and the answer is kept; an unanswered question stays undecided.
func TestFirstOpenAsksTheUpdateQuestion(t *testing.T) {
	for _, c := range []struct {
		name, answer, want string
	}{{"yes", "y\n", "update_check=on"}, {"default no", "\n", "update_check=off"}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			t.Setenv("AKAM_UPDATE_QUESTION", "1")
			cameraOn090(t, e)
			_, r := runScriptIn(t, e, c.answer, keyRow{"esc", 0})
			expectRC(t, r, 0)
			if !strings.Contains(r.out, "Look for a newer firmware?") {
				t.Errorf("no question:\n%s", r.out)
			}
			b, _ := os.ReadFile(filepath.Join(e.state, "settings"))
			if !strings.Contains(string(b), c.want) {
				t.Errorf("settings: %q, want %s", b, c.want)
			}
		})
	}
	e := newEnv(t)
	t.Setenv("AKAM_UPDATE_QUESTION", "1")
	cameraOn090(t, e)
	setUpdateCheck(t, e, "off")
	_, r := runScriptIn(t, e, "", keyRow{"esc", 0})
	expectRC(t, r, 0)
	if strings.Contains(r.out, "Look for a newer firmware?") {
		t.Error("asked after the user decided")
	}
}
