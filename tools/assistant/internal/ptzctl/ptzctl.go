// Package ptzctl moves the head of a pan-tilt camera from the keyboard, gently: a move is a held
// velocity with a short lease (the camera stops by itself when the calls stop, so a lost key release
// or a closed terminal never leaves the motor running), at most a few commands a second, small speeds,
// and a fallback to single steps on a camera without ptz.vel. Nothing here talks to the network: the
// caller gives an Actor (the camera API of the 2K).
package ptzctl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Actor runs one action of the camera (POST /actions/<name>).
type Actor interface {
	Action(ctx context.Context, name string, args map[string]string) error
}

// Speed levels: the velocity sent (-1..1 of the camera's range). The head is slow on purpose.
var speeds = []struct {
	Name string
	V    float64
}{{"slow", 0.3}, {"medium", 0.55}, {"fast", 0.85}}

// Lease is how long the camera keeps moving after a call; a held key refreshes it (the camera allows
// 150 to 2000 ms; the default is 450).
const Lease = 450 * time.Millisecond

// MinGap is the shortest time between two commands: 4 a second at most (the camera accepts 5).
const MinGap = 250 * time.Millisecond

// Dir is a direction of the arrows.
type Dir string

const (
	Left  Dir = "left"
	Right Dir = "right"
	Up    Dir = "up"
	Down  Dir = "down"
)

// Controller sends the commands of one PTZ session.
type Controller struct {
	API Actor
	Now func() time.Time
	// Flush, when set, is called after a command that took MinGap or longer (a slow link): the key repeats
	// that piled up meanwhile are stale (the key may already be released) and the caller drops them, so the
	// head never goes on after the release.
	Flush    func()
	speed    int
	steps    bool // the camera has no ptz.vel: single steps
	last     time.Time
	Moving   Dir
	sentVel  bool
	Sent     int // commands sent (for the tests and the log)
	Throttle int // commands dropped by the rate limit
}

// New returns a controller at the slowest speed.
func New(api Actor) *Controller { return &Controller{API: api, Now: time.Now} }

// Speed is the current level (0 slow, 1 medium, 2 fast) and its name.
func (c *Controller) Speed() (int, string) { return c.speed, speeds[c.speed].Name }

// Faster and Slower change the speed level (they stay in range).
func (c *Controller) Faster() { c.speed = min(c.speed+1, len(speeds)-1) }
func (c *Controller) Slower() { c.speed = max(c.speed-1, 0) }

// UsesSteps reports that the camera answered like one without ptz.vel.
func (c *Controller) UsesSteps() bool { return c.steps }

func (c *Controller) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// ErrBusy is returned when the camera cannot move now (parked, calibrating, motor down).
var ErrBusy = errors.New("the head cannot move now (it is parked, calibrating or the motor is down)")

func axes(d Dir, v float64) (pan, tilt string) {
	f := func(x float64) string { return fmt.Sprintf("%.2f", x) }
	switch d {
	case Left:
		return f(-v), "0"
	case Right:
		return f(v), "0"
	case Up:
		return "0", f(v)
	case Down:
		return "0", f(-v)
	}
	return "0", "0"
}

// Move is called for every arrow key event (a held key repeats). It sends a held velocity, or a step
// when the camera has no velocity action. Calls closer than MinGap are dropped (the lease of the last
// command still runs). It returns whether a command was sent.
func (c *Controller) Move(ctx context.Context, d Dir) (bool, error) {
	if d != Left && d != Right && d != Up && d != Down {
		return false, errors.New("not a direction")
	}
	now := c.now()
	if d == c.Moving && !c.last.IsZero() && now.Sub(c.last) < MinGap {
		c.Throttle++
		return false, nil
	}
	if d != c.Moving && !c.last.IsZero() && now.Sub(c.last) < MinGap/2 {
		c.Throttle++
		return false, nil
	}
	defer func() {
		if c.Flush != nil && c.now().Sub(now) >= MinGap {
			c.Flush()
		}
	}()
	if !c.steps {
		pan, tilt := axes(d, speeds[c.speed].V)
		err := c.API.Action(ctx, "ptz.vel", map[string]string{"pan": pan, "tilt": tilt, "lease_ms": fmt.Sprint(Lease.Milliseconds())})
		switch {
		case err == nil:
			c.last, c.Moving, c.sentVel = now, d, true
			c.Sent++
			return true, nil
		case isUnavailable(err):
			return false, ErrBusy
		case isNotFound(err) && !c.sentVel:
			c.steps = true // no velocity on this camera: single steps from now on
		default:
			return false, err
		}
	}
	if err := c.API.Action(ctx, "ptz.step", map[string]string{"dir": string(d)}); err != nil {
		if isUnavailable(err) {
			return false, ErrBusy
		}
		return false, err
	}
	c.last, c.Moving = now, d
	c.Sent++
	return true, nil
}

// Stop ends a held move at once (velocity zero on both axes). It is safe to call when nothing moves.
func (c *Controller) Stop(ctx context.Context) error {
	c.Moving = ""
	if c.steps || !c.sentVel {
		return nil
	}
	c.last = time.Time{}
	return c.API.Action(ctx, "ptz.vel", map[string]string{"pan": "0", "tilt": "0", "lease_ms": "150"})
}

// Home sends the head to its home position; Park turns the lens away. Both stop a held move first.
func (c *Controller) Home(ctx context.Context) error { return c.simple(ctx, "ptz.home") }
func (c *Controller) Park(ctx context.Context) error { return c.simple(ctx, "ptz.park") }

func (c *Controller) simple(ctx context.Context, name string) error {
	_ = c.Stop(ctx)
	err := c.API.Action(ctx, name, nil)
	if isUnavailable(err) {
		return ErrBusy
	}
	if err == nil {
		c.Sent++
	}
	return err
}

// Error answers of the camera are matched on their text (the API error carries the status and the name).
func isUnavailable(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "409") || strings.Contains(err.Error(), "unavailable"))
}

func isNotFound(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "not_found") || strings.Contains(err.Error(), "unknown action"))
}
