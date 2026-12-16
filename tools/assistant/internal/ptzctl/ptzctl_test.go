package ptzctl

import (
	"context"
	"errors"
	"testing"
	"time"
)

type call struct {
	name string
	args map[string]string
}

type fake struct {
	calls []call
	err   func(name string) error
}

func (f *fake) Action(_ context.Context, name string, args map[string]string) error {
	f.calls = append(f.calls, call{name, args})
	if f.err != nil {
		return f.err(name)
	}
	return nil
}

func ctl(f *fake) (*Controller, *time.Time) {
	t := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := New(f)
	c.Now = func() time.Time { return t }
	return c, &t
}

func TestMoveSendsAShortLeasedVelocityAtASlowSpeed(t *testing.T) {
	f := &fake{}
	c, _ := ctl(f)
	if sent, err := c.Move(context.Background(), Right); !sent || err != nil {
		t.Fatalf("%v %v", sent, err)
	}
	a := f.calls[0]
	if a.name != "ptz.vel" || a.args["pan"] != "0.30" || a.args["tilt"] != "0" || a.args["lease_ms"] != "450" {
		t.Errorf("call: %+v", a)
	}
	c.Move(context.Background(), Down)
	// the other direction right after is dropped too (a direction change cannot beat the rate limit)
	if len(f.calls) != 1 {
		t.Errorf("a direction change inside the gap was sent: %v", f.calls)
	}
}

func TestRateLimitDropsRepeatsInsideTheGap(t *testing.T) {
	f := &fake{}
	c, now := ctl(f)
	for i := 0; i < 50; i++ { // a held key repeats every 30 ms for 1.5 s
		c.Move(context.Background(), Left)
		*now = now.Add(30 * time.Millisecond)
	}
	if c.Sent > 7 || c.Sent < 4 {
		t.Errorf("%d commands in 1.5 s (the limit is 4 a second)", c.Sent)
	}
	if c.Throttle == 0 {
		t.Error("nothing was throttled")
	}
}

func TestSpeedLevelsStayInRange(t *testing.T) {
	c, now := ctl(&fake{})
	c.Slower()
	if i, n := c.Speed(); i != 0 || n != "slow" {
		t.Errorf("%d %s", i, n)
	}
	c.Faster()
	c.Faster()
	c.Faster()
	if i, n := c.Speed(); i != 2 || n != "fast" {
		t.Errorf("%d %s", i, n)
	}
	f := &fake{}
	c.API = f
	c.Move(context.Background(), Up)
	*now = now.Add(time.Second)
	if f.calls[0].args["tilt"] != "0.85" {
		t.Errorf("tilt %v", f.calls[0].args)
	}
	c.Move(context.Background(), Down)
	if f.calls[len(f.calls)-1].args["tilt"] != "-0.85" {
		t.Errorf("down %v", f.calls[len(f.calls)-1].args)
	}
}

// A camera without ptz.vel is moved by single steps, and the head is never driven by a loop of them
// faster than the rate limit.
func TestFallsBackToStepsWhenThereIsNoVelocity(t *testing.T) {
	f := &fake{err: func(n string) error {
		if n == "ptz.vel" {
			return errors.New("camera answered 404 not_found")
		}
		return nil
	}}
	c, _ := ctl(f)
	if sent, err := c.Move(context.Background(), Left); !sent || err != nil {
		t.Fatalf("%v %v", sent, err)
	}
	if !c.UsesSteps() || len(f.calls) != 2 || f.calls[1].name != "ptz.step" || f.calls[1].args["dir"] != "left" {
		t.Errorf("calls: %+v", f.calls)
	}
	// from now on no velocity is tried again
	c.Now = func() time.Time { return time.Date(2026, 12, 10, 12, 0, 5, 0, time.UTC) }
	c.Move(context.Background(), Right)
	if f.calls[len(f.calls)-1].name != "ptz.step" || len(f.calls) != 3 {
		t.Errorf("calls: %+v", f.calls)
	}
}

func TestBusyHeadIsAnExplainedRefusal(t *testing.T) {
	f := &fake{err: func(string) error { return errors.New("camera answered 409 unavailable") }}
	c, _ := ctl(f)
	if _, err := c.Move(context.Background(), Left); !errors.Is(err, ErrBusy) {
		t.Errorf("err = %v", err)
	}
	if err := c.Home(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("home: %v", err)
	}
}

func TestStopSendsZeroVelocityOnlyAfterAMove(t *testing.T) {
	f := &fake{}
	c, now := ctl(f)
	c.Stop(context.Background())
	if len(f.calls) != 0 {
		t.Error("stop with nothing moving sent a command")
	}
	c.Move(context.Background(), Left)
	*now = now.Add(time.Second)
	c.Stop(context.Background())
	last := f.calls[len(f.calls)-1]
	if last.name != "ptz.vel" || last.args["pan"] != "0" || last.args["tilt"] != "0" {
		t.Errorf("stop: %+v", last)
	}
	if c.Moving != "" {
		t.Error("still moving")
	}
}

func TestHomeAndParkStopFirst(t *testing.T) {
	f := &fake{}
	c, now := ctl(f)
	c.Move(context.Background(), Left)
	*now = now.Add(time.Second)
	if err := c.Park(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := len(f.calls)
	if f.calls[n-2].args["pan"] != "0" || f.calls[n-1].name != "ptz.park" {
		t.Errorf("calls: %+v", f.calls)
	}
}

func TestOtherErrorsAreReturned(t *testing.T) {
	f := &fake{err: func(string) error { return errors.New("boom") }}
	c, _ := ctl(f)
	if _, err := c.Move(context.Background(), Left); err == nil || errors.Is(err, ErrBusy) {
		t.Errorf("err = %v", err)
	}
	if _, err := c.Move(context.Background(), Dir("sideways")); err == nil {
		t.Error("a bad direction")
	}
}

// slowLink is a camera whose every call takes a second, with a key held down for that second: the repeats
// pile up in a queue while a call is in progress. The key is released afterwards; whatever is still queued
// then must not move the head.
type slowLink struct {
	fake
	now   *time.Time
	queue int // queued key repeats
	held  int // repeats that arrive during the first call (the key is held for that second)
	moves int
}

func (s *slowLink) Action(ctx context.Context, name string, args map[string]string) error {
	*s.now = s.now.Add(time.Second)
	s.queue += s.held
	s.held = 0
	if name == "ptz.vel" && args["pan"] != "0" {
		s.moves++
	}
	return s.fake.Action(ctx, name, args)
}

func TestSlowLinkDoesNotMoveTheHeadAfterTheRelease(t *testing.T) {
	s := &slowLink{held: 30}
	c := New(s)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s.now = &now
	c.Now = func() time.Time { return now }
	c.Flush = func() { s.queue = 0 } // what the screen does with the keys that piled up
	s.queue = 1                      // the first press
	for s.queue > 0 {
		s.queue--
		if _, err := c.Move(context.Background(), Right); err != nil {
			t.Fatal(err)
		}
	}
	if s.moves != 1 {
		t.Errorf("%d moves for one press held for a second on a 1 s link: the queued repeats moved the head after the release", s.moves)
	}
}
