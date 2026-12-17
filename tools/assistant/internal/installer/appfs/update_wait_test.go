package appfs

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Step 4 without a person: the update waits by itself for the camera to go down then answer again (#16), never
// reboots it, and says what to do when that does not happen.

// waitDeps is the update with no PowerCycle prompt. After the flash returned, script(n) says whether the n-th
// connection attempt (1-based) reaches the camera.
func (u *uworld) waitDeps(script func(n int) bool) (RunDeps, *int) {
	d := u.deps()
	d.PowerCycle = nil
	flash, inner := d.Flash, d.FlashDeps.Dial
	written, n := false, 0
	d.Flash = func(p Plan, c Confirmation, fd Deps) (*FlashResult, error) {
		r, err := flash(p, c, fd)
		written = err == nil && r != nil && r.Written
		return r, err
	}
	d.FlashDeps.Dial = func(port int) (Conn, error) {
		if !written {
			return inner(port)
		}
		n++
		if !script(n) {
			return nil, errors.New("no route to host")
		}
		return inner(port)
	}
	d.RebootPoll, d.RebootTimeout = time.Second, 20*time.Second
	return d, &n
}

func (u *uworld) assertNoRebootSent(t *testing.T) {
	t.Helper()
	for _, c := range u.cam.cmds {
		for _, bad := range []string{"reboot", "poweroff", "halt"} {
			if strings.Contains(c, bad) {
				t.Fatalf("the camera was sent %q", c)
			}
		}
	}
}

func TestWaitSeesTheCameraGoDownThenComeBack(t *testing.T) {
	u := newUWorld(t)
	p := u.prepare(t)
	// answers (still up), then 3 looks down, then back
	d, looks := u.waitDeps(func(n int) bool { return n <= 2 || n >= 6 })
	var said []string
	d.Say = func(s string) { said = append(said, s); u.out = append(u.out, s) }
	res, err := RunUpdate(p, d)
	if err != nil || !res.Verified || !res.Written {
		t.Fatalf("%v %+v", err, res)
	}
	if u.cycled != 0 {
		t.Error("the PowerCycle prompt ran")
	}
	all := strings.Join(said, "\n")
	for _, w := range []string{"waits for it to go down and come back", "The camera is down", "The camera answers again", "Step 5 of 5"} {
		if !strings.Contains(all, w) {
			t.Errorf("missing %q in:\n%s", w, all)
		}
	}
	if strings.Index(all, "The camera answers again") > strings.Index(all, "Step 5 of 5") {
		t.Error("step 5 started before the camera was back")
	}
	if *looks < 6 {
		t.Errorf("%d looks", *looks)
	}
	u.assertNoRebootSent(t)
}

func TestWaitIgnoresASingleHiccupBeforeThePowerCycle(t *testing.T) {
	u := newUWorld(t)
	p := u.prepare(t)
	// look 2 fails alone (a Wi-Fi blip): not a power cycle. Down for looks 5-6, back at 7.
	d, _ := u.waitDeps(func(n int) bool { return n != 2 && n != 5 && n != 6 })
	var said []string
	d.Say = func(s string) { said = append(said, s) }
	if _, err := RunUpdate(p, d); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(said, "\n")
	if strings.Count(all, "The camera is down") != 1 {
		t.Fatalf("the blip counted as down:\n%s", all)
	}
}

func TestWaitTimesOutWhenTheCameraNeverGoesDown(t *testing.T) {
	u := newUWorld(t)
	p := u.prepare(t)
	d, looks := u.waitDeps(func(int) bool { return true })
	res, err := RunUpdate(p, d)
	if err == nil || res.Verified || !strings.Contains(err.Error(), "never went down") || !strings.Contains(err.Error(), "akam update") {
		t.Fatal(err)
	}
	if *looks != 20 {
		t.Errorf("%d looks, want 20 (the timeout)", *looks)
	}
	if cur, _, _ := u.store.Load("current"); string(cur) != string(u.old) {
		t.Fatal("current was promoted")
	}
	u.assertNoRebootSent(t)
}

func TestWaitTimesOutWhenTheCameraNeverComesBack(t *testing.T) {
	u := newUWorld(t)
	p := u.prepare(t)
	d, looks := u.waitDeps(func(n int) bool { return n <= 1 })
	_, err := RunUpdate(p, d)
	if err == nil || !strings.Contains(err.Error(), "did not come back") || !strings.Contains(err.Error(), "SD card") {
		t.Fatal(err)
	}
	if *looks != 20 {
		t.Errorf("%d looks, want 20", *looks)
	}
	u.assertNoRebootSent(t)
}

func TestWaitCanBeSkippedByTheOperator(t *testing.T) {
	u := newUWorld(t)
	p := u.prepare(t)
	d, looks := u.waitDeps(func(int) bool { return true })
	ch := make(chan struct{})
	close(ch) // "it is already back"
	d.SkipWait = func() <-chan struct{} { return ch }
	res, err := RunUpdate(p, d)
	if err != nil || !res.Verified {
		t.Fatalf("%v %+v", err, res)
	}
	if *looks != 1 { // only step 5's own connection
		t.Errorf("%d looks, want 1", *looks)
	}
}
