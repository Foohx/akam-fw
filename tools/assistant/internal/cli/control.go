package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/changelog"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ptzctl"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testhook"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// Control of a 2K from the session (screens 7, 8 and 11c): live state, the quick settings applied at
// once and logged, the RTSP link, the PTZ with the arrow keys and the reboot with a typed word. It goes
// through the signed API of the camera (write scope); the 1080p keeps its controls in Options.

// CamControl is what the control screens need from the camera: the signed API of the 2K, or a fake.
type CamControl interface {
	State(ctx context.Context) (map[string]string, error)
	Settings(ctx context.Context) (map[string]string, error)
	Patch(ctx context.Context, kv map[string]string) (akamapi.PatchResult, error)
	Action(ctx context.Context, name string, args map[string]string) error
}

func (a *App) controlAPI(ip string) (CamControl, error) {
	if a.Hooks.Control != nil {
		return a.Hooks.Control(ip)
	}
	return a.api2K(ip)
}

// canControl says whether this camera has the control screens (a 2K with an address).
func (a *App) canControl() bool {
	return a.is2K() && a.camAddr() != ""
}

type quick struct {
	label, key string
	choices    []string
	values     []string // the value sent for each choice
	slider     bool
	note       func(set map[string]string) string
}

var boolValues = []string{"1", "0"}

var quickRows = []quick{
	{label: "Front LED", key: "led.mode", choices: []string{"auto", "on", "off"}, values: []string{"auto", "on", "off"}},
	{label: "Night vision", key: "night.ir_led", choices: []string{"auto", "off"}, values: []string{"auto", "off"}},
	{label: "Brightness", key: "image.brightness", slider: true},
	{label: "Contrast", key: "image.contrast", slider: true},
	{label: "Motion detection", key: "motion.enabled", choices: []string{"on", "off"}, values: boolValues,
		note: func(s map[string]string) string {
			if v := s["motion.sensitivity"]; v != "" {
				return "sensitivity " + ui.Sanitize(v)
			}
			return ""
		}},
	{label: "Person tracking", key: "track.enabled", choices: []string{"on", "off"}, values: boolValues,
		note: func(s map[string]string) string {
			if s["detect.enabled"] == "0" { // the tracker is fed by the person inference: it would be on and never move
				return "needs person detection"
			}
			return ""
		}},
	{label: "Microphone", key: "audio.mic_enable", choices: []string{"on", "off"}, values: boolValues},
	{label: "MQTT", key: "mqtt.enabled", choices: []string{"on", "off"}, values: boolValues},
	{label: "ONVIF", key: "onvif.enabled", choices: []string{"on", "off"}, values: boolValues},
	// akam.conf detect= (like the install question); read when the app starts, so a change asks for the restart
	{label: "Person detection", key: "detect.enabled", choices: []string{"on", "off"}, values: boolValues,
		note: func(s map[string]string) string {
			if s["detect.enabled"] == "0" {
				return "off: tracking and patrol scenes need it"
			}
			return "applies after the camera restarts"
		}},
}

const sliderStep = 5

func upText(secs string) string {
	n, err := strconv.Atoi(secs)
	if err != nil || n < 0 {
		return ""
	}
	d, h, m := n/86400, n/3600%24, n/60%60
	if d > 0 {
		return fmt.Sprintf("up %d d %02d:%02d", d, h, m)
	}
	return fmt.Sprintf("up %02d:%02d", h, m)
}

func (a *App) controlData(name, ip string, set, st map[string]string, applied int) screens.Control {
	c := screens.Control{Camera: ui.Sanitize(name), Online: len(st) > 0, CanPTZ: st["ptz.state"] != "" || set["track.enabled"] != "",
		Status: "online", Stream: fmt.Sprintf("rtsp://%s:%d/stream0", ui.Sanitize(ip), a.Env.PortRTSP)}
	if v := ui.Sanitize(a.St.Get("camera_fw")); v != "" {
		c.Status += " · Akam " + v
	}
	if !c.Online {
		c.Status = "not answering"
	}
	var live []string
	if u := upText(st["sys.uptime_s"]); u != "" {
		live = append(live, u)
	}
	if v := st["net.wifi_rssi"]; v != "" && v != "0" {
		live = append(live, "Wi-Fi "+ui.Sanitize(v)+" dBm")
	}
	if st["night.active"] == "1" {
		live = append(live, "night")
	} else if st["night.active"] == "0" {
		live = append(live, "day")
	}
	if len(live) > 0 {
		c.Live = append(c.Live, strings.Join(live, " · "))
	}
	var seen []string
	switch st["motion.active"] {
	case "1":
		seen = append(seen, "motion "+ui.Sanitize(orStr(st["motion.dir"], "yes")))
	case "0":
		seen = append(seen, "motion none")
	}
	if v := st["detect.person"]; v != "" {
		seen = append(seen, "person "+ui.Sanitize(v))
	}
	if v := st["rtsp.clients"]; v != "" {
		seen = append(seen, "viewers "+ui.Sanitize(v))
	}
	if len(seen) > 0 {
		c.Live = append(c.Live, strings.Join(seen, " · "))
	}
	if p, t := st["ptz.pan"], st["ptz.tilt"]; p != "" && p != "-1" {
		c.Live = append(c.Live, "head pan "+ui.Sanitize(p)+" tilt "+ui.Sanitize(t)+" ("+ui.Sanitize(st["ptz.state"])+")")
	}
	for i, q := range quickRows {
		row := screens.CtlRow{Label: q.label, Applied: i == applied}
		v, ok := set[q.key]
		row.Known = ok
		if q.slider {
			row.Slider, row.Max = true, 100
			row.Val, _ = strconv.Atoi(v)
		} else {
			row.Choices, row.Cur = q.choices, -1
			for k, cv := range q.values {
				if cv == v {
					row.Cur = k
				}
			}
		}
		if q.note != nil {
			row.Note = q.note(set)
		}
		c.Rows = append(c.Rows, row)
	}
	return c
}

// controlScreen is screen 7 for one camera; Esc returns.
func (a *App) controlScreen(bd ui.Boarder, d *dash, name string) {
	if name != a.Cams.Name {
		if err := a.useCamera(name); err != nil {
			a.boardAction(bd, "Control", func() error { return a.UI.Fail("cannot open the camera "+ui.Sanitize(name)+".", err.Error()) })
			return
		}
	}
	if !a.canControl() {
		a.boardAction(bd, "Control", func() error {
			return a.UI.Fail("Control is for the Rotatable 2K (it goes through the camera's signed API).", "the 1080p keeps its settings in Options (o).")
		})
		return
	}
	ip := a.camAddr()
	cl, err := a.controlAPI(ip)
	if err != nil {
		a.boardAction(bd, "Control", func() error { return err })
		return
	}
	applied := -1
	for {
		ctx, cancel := context.WithTimeout(a.ctxOrBackground(), 15*time.Second)
		set, serr := cl.Settings(ctx)
		st, _ := cl.State(ctx)
		cancel()
		if serr != nil {
			a.boardAction(bd, "Control", func() error { return a.api2KFail(serr) })
			return
		}
		a.observeSettings(set)
		data := a.controlData(name, ip, set, st, applied)
		b := ui.Board{Frame: screens.ControlScreen(data), Keys: []ui.BoardKey{{Key: "left"}, {Key: "right"}, {Key: "p"}, {Key: "y"}, {Key: "l"}, {Key: "R"}},
			Help: []string{"Left and right change the line under the cursor; it is applied at once and written in the change log.",
				"p moves the head with the arrow keys (2K), y shows the RTSP link, l opens the change log, R restarts the camera after you type reboot."}}
		for _, q := range quickRows {
			b.Rows = append(b.Rows, ui.BoardRow{ID: q.key})
		}
		bd.SetBoard(b)
		key, row, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		applied = -1
		switch key {
		case "left", "right":
			if row >= 0 && row < len(quickRows) {
				if a.applyQuick(bd, cl, quickRows[row], set, key == "right") {
					applied = row
					if quickRows[row].key == "detect.enabled" {
						// the camera application reads akam.conf detect= only when it starts: the usual restart confirmation (the typed word) follows; Esc leaves it pending
						a.boardAction(bd, "Person detection", func() error {
							a.UI.Say("  The person detection is saved in akam.conf; it takes effect when the camera application restarts.")
							return nil
						})
						key = "R"
					}
				}
			}
		}
		switch key {
		case "p":
			a.ptzScreen(bd, cl, name, st)
		case "y":
			a.boardAction(bd, "RTSP link", func() error {
				a.UI.Say("  RTSP link: " + data.Stream)
				if how := a.copyText(data.Stream); how != "" {
					a.UI.Good("  Copied to the " + how + ".")
				} else {
					a.UI.Say("  No clipboard was found: select the link above to copy it.")
				}
				a.UI.Say("  If a stream password is set, it goes before the address: rtsp://USER:PASSWORD@...")
				return nil
			})
		case "l":
			a.changeLogScreen(bd, name)
		case "R":
			a.rebootScreen(bd, name, ip)
		}
	}
}

// applyQuick sends one quick setting and records it; it reports whether the camera accepted it.
func (a *App) applyQuick(bd ui.Boarder, cl CamControl, q quick, set map[string]string, forward bool) bool {
	cur := set[q.key]
	var next string
	if q.slider {
		n, err := strconv.Atoi(cur)
		if err != nil {
			return false
		}
		if forward {
			n = min(n+sliderStep, 100)
		} else {
			n = max(n-sliderStep, 0)
		}
		next = strconv.Itoa(n)
	} else {
		at := -1
		for i, v := range q.values {
			if v == cur {
				at = i
			}
		}
		to := at + 1
		if !forward {
			to = at - 1
		}
		if at < 0 || to < 0 || to >= len(q.values) {
			return false
		}
		next = q.values[to]
	}
	if next == cur || a.UI.Dry() {
		return false
	}
	if q.key == "track.enabled" && next == "1" && set["detect.enabled"] == "0" {
		a.boardAction(bd, "Control", func() error {
			return a.UI.Fail("person tracking needs person detection, which is off.", "turn on Person detection (the line below), then restart the camera.")
		})
		return false
	}
	ctx, cancel := context.WithTimeout(a.ctxOrBackground(), 15*time.Second)
	defer cancel()
	res, err := cl.Patch(ctx, map[string]string{q.key: next})
	if err != nil {
		a.boardAction(bd, "Control", func() error { return a.api2KFail(err) })
		return false
	}
	if r, ok := res.Results[q.key]; !ok || !r.OK {
		a.boardAction(bd, "Control", func() error {
			return a.UI.Fail("the camera refused "+q.label+": "+ui.Sanitize(strings.TrimSpace(r.Error+" "+r.Detail))+".", "nothing was changed.")
		})
		return false
	}
	a.withChangeSourceNoErr(changelog.SrcAssistant, "Control", func() { a.recordChange(q.key, next) })
	return true
}

func (a *App) withChangeSourceNoErr(src, where string, fn func()) {
	_ = a.withChangeSource(src, where, func() error { fn(); return nil })
}

// ---------------------------------------------------------------- PTZ

// ptzScreen is screen 8: the arrows move the head, nothing else does. Every key press (a held key
// repeats) sends one leased velocity, at most four a second; when the keys stop, the camera stops by
// itself. Leaving the screen stops the head.
func (a *App) ptzScreen(bd ui.Boarder, cl CamControl, name string, st map[string]string) {
	pc := ptzctl.New(cl)
	if dr, ok := bd.(interface {
		DrainBoardKeys(drop func(key string) bool)
	}); ok {
		// on a slow link the repeats of a held arrow queue up behind the call in progress: drop them, the head must stop with the key
		pc.Flush = func() {
			dr.DrainBoardKeys(func(k string) bool { return k == "up" || k == "down" || k == "left" || k == "right" })
		}
	}
	ctx := a.ctxOrBackground()
	defer func() { _ = pc.Stop(ctx) }()
	problem := ""
	lastState := time.Time{}
	for {
		if time.Since(lastState) > 1500*time.Millisecond {
			c2, cancel := context.WithTimeout(ctx, 5*time.Second)
			if s, err := cl.State(c2); err == nil {
				st = s
			}
			cancel()
			lastState = time.Now()
		}
		pan, tilt := -1, -1
		if v, err := strconv.Atoi(st["ptz.pan"]); err == nil {
			pan = v
		}
		if v, err := strconv.Atoi(st["ptz.tilt"]); err == nil {
			tilt = v
		}
		_, sp := pc.Speed()
		i, _ := pc.Speed()
		// the camera's own range, when it reports one (ptz.pan_max, ptz.tilt_max); no guessed scale otherwise
		panMax, tiltMax := atoiOr(st["ptz.pan_max"], 0), atoiOr(st["ptz.tilt_max"], 0)
		d := screens.PTZ{Camera: ui.Sanitize(name), Moving: string(pc.Moving), Pan: pan, Tilt: tilt, PanMax: panMax, TiltMax: tiltMax,
			Speed: i, SpeedTxt: sp, Steps: pc.UsesSteps(), Problem: problem}
		bd.SetBoard(ui.Board{Frame: screens.PTZScreen(d), Pass: []string{"up", "down", "left", "right", "+", "-", "=", "h", "k"},
			Help: []string{"Hold an arrow to move the head; it is slow on purpose and stops by itself a moment after the key is released.",
				"+ and - change the speed, h goes to the home position, k parks the lens (privacy). Only the arrows move the head."}})
		key, _, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		problem = ""
		var merr error
		switch key {
		case "up", "down", "left", "right":
			_, merr = pc.Move(ctx, ptzctl.Dir(key))
		case "+", "=":
			pc.Faster()
		case "-":
			pc.Slower()
		case "h":
			merr = pc.Home(ctx)
		case "k":
			merr = pc.Park(ctx)
		}
		switch {
		case errors.Is(merr, ptzctl.ErrBusy):
			problem = "the head cannot move now (parked, calibrating or the motor is down)"
		case merr != nil:
			problem = "the camera did not take the command: " + ui.Sanitize(merr.Error())
		}
		if key == "h" || key == "k" {
			lastState = time.Time{}
		}
	}
}

// ---------------------------------------------------------------- reboot

// rebootScreen is screen 11c: the amber box with the word typed live in it, then the wait for the camera.
// Enter without the exact word does nothing; Esc cancels.
func (a *App) rebootScreen(bd ui.Boarder, name, ip string) {
	typed := ""
	for {
		d := screens.Reboot{Camera: ui.Sanitize(name), Online: true, Typed: typed}
		bd.SetBoard(ui.Board{Frame: screens.RebootScreen(d), Capture: true, Rows: []ui.BoardRow{{ID: "confirm"}},
			Help: []string{"Type the word shown, then Enter. The camera restarts over SSH and the assistant waits for it. Esc cancels."}})
		key, _, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		if v, ok := strings.CutPrefix(key, "text:"); ok {
			typed = v
			continue
		}
		if key == "enter" && typed == screens.RebootWord {
			break
		}
	}
	if a.UI.Dry() {
		a.boardAction(bd, "Reboot", func() error {
			a.UI.Say("  WOULD restart " + ui.Sanitize(name) + " over SSH.")
			return nil
		})
		return
	}
	if err := a.rebootConfirmed(ip, typed); err != nil {
		a.boardAction(bd, "Reboot", func() error { return err })
		return
	}
	back, secs, wentDown := a.waitForCamera(ip, func(el time.Duration) {
		bd.SetBoard(ui.Board{Frame: screens.RebootScreen(screens.Reboot{Camera: ui.Sanitize(name), Online: true, Typed: typed, Wait: fmt.Sprintf("%d s", int(el.Seconds()))})})
	})
	a.boardAction(bd, "Reboot", func() error {
		if !wentDown {
			a.UI.Warn(fmt.Sprintf("%s never went down: it did not restart (its SSH port kept answering). Nothing proves the command was run.", ui.Sanitize(name)))
		} else if back {
			a.UI.Good(fmt.Sprintf("  %s is back after %d s.", ui.Sanitize(name), secs))
		} else {
			a.UI.Warn("the camera did not answer again within 3 minutes. Check its power and Wi-Fi light.")
		}
		return nil
	})
}

// waitForCamera first waits to see the camera's SSH port go down (at most 40 s: a camera that never
// goes down did not restart), then waits until the port answers again, at most 3 minutes in all;
// tick is called every second or so with the time waited. wentDown is false when the port never
// stopped answering; back is true when it answered again after going down.
func (a *App) waitForCamera(ip string, tick func(time.Duration)) (back bool, secs int, wentDown bool) {
	downLimit, every, limit := 40*time.Second, 2*time.Second, 180*time.Second
	if testhook.Env("AKAM_REBOOT_FAST") != "" {
		downLimit, every, limit = 300*time.Millisecond, 10*time.Millisecond, 3*time.Second
	}
	ctx := a.ctxOrBackground()
	start := time.Now()
	sleep := func(d time.Duration) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			tick(time.Since(start))
			step := min(time.Second, time.Until(end))
			select {
			case <-time.After(max(step, time.Millisecond)):
			case <-ctx.Done():
				return false
			}
		}
		return true
	}
	dial := a.Hooks.Discover.Dial
	up := func() bool {
		c2, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var conn net.Conn
		var err error
		if dial != nil {
			conn, err = dial(c2, "tcp", net.JoinHostPort(ip, fmt.Sprint(a.Env.PortSSH)))
		} else {
			conn, err = (&net.Dialer{}).DialContext(c2, "tcp", net.JoinHostPort(ip, fmt.Sprint(a.Env.PortSSH)))
		}
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
	for up() {
		if time.Since(start) >= downLimit || !sleep(every) {
			return false, int(time.Since(start).Seconds()), false
		}
	}
	for time.Since(start) < limit {
		if !sleep(every) {
			return false, 0, true
		}
		if up() {
			return true, int(time.Since(start).Seconds()), true
		}
	}
	return false, int(time.Since(start).Seconds()), true
}

func atoiOr(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}
