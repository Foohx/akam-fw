// Package prefs holds the settings of the assistant itself (not of one camera): whether the home
// screen probes the cameras, how long it waits, and whether it may look online for a newer
// firmware. They live in one small file, "settings", in the state folder, as key=value lines.
//
// Nothing here is a secret. A missing, unreadable or hand-edited file never breaks the assistant:
// every value falls back to its default or is clamped to its bounds.
package prefs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
)

// File is the name of the settings file in the state folder.
const File = "settings"

// Update-check modes.
const (
	UpdateAsk = "ask" // not decided yet: the assistant asks once, and checks nothing before the answer
	UpdateOn  = "on"
	UpdateOff = "off"
)

// Keys of the file.
const (
	KeyPoll         = "poll"            // on | off
	KeyPollTimeout  = "poll_timeout_ms" // per camera
	KeyPollParallel = "poll_parallel"   // cameras probed at once
	KeyUpdateCheck  = "update_check"    // ask | on | off
	KeyColors       = "colors"          // auto | dark | light | none
)

// Bounds and defaults of the numeric settings.
const (
	DefaultPollTimeoutMS = 1500
	MinPollTimeoutMS     = 200
	MaxPollTimeoutMS     = 5000
	DefaultPollParallel  = 6
	MinPollParallel      = 1
	MaxPollParallel      = 16
)

// Settings are the assistant settings, already validated.
type Settings struct {
	Poll         bool          // probe the known cameras when the home screen opens (local network only)
	PollTimeout  time.Duration // wait per camera
	PollParallel int           // cameras probed at once
	UpdateCheck  string        // UpdateAsk, UpdateOn, UpdateOff
	Colors       string        // auto, dark, light or none
}

// Defaults are the settings of a first run: probing on, bounded; no internet check until asked.
func Defaults() Settings {
	return Settings{
		Poll:         true,
		PollTimeout:  DefaultPollTimeoutMS * time.Millisecond,
		PollParallel: DefaultPollParallel,
		UpdateCheck:  UpdateAsk,
		Colors:       "auto",
	}
}

// Info describes one key, for a settings screen or `settings show`.
type Info struct {
	Key, Default, Allowed, Doc string
}

// Keys lists the settings in display order.
func Keys() []Info {
	return []Info{
		{KeyPoll, "on", "on, off", "look for the cameras on your local network when the home screen opens"},
		{KeyPollTimeout, strconv.Itoa(DefaultPollTimeoutMS), fmt.Sprintf("%d to %d (milliseconds)", MinPollTimeoutMS, MaxPollTimeoutMS), "how long to wait for one camera"},
		{KeyPollParallel, strconv.Itoa(DefaultPollParallel), fmt.Sprintf("%d to %d", MinPollParallel, MaxPollParallel), "how many cameras to look for at once"},
		{KeyColors, "auto", "auto, dark, light, none", "the colours of the full-screen interface (none: no colour, like NO_COLOR)"},
		{KeyUpdateCheck, UpdateAsk, "ask, on, off", "look online for a newer firmware (ask: not decided yet, nothing is checked)"},
	}
}

// Normalize validates a value for a key and returns its canonical form.
func Normalize(key, val string) (string, error) {
	val = strings.ToLower(strings.TrimSpace(val))
	switch key {
	case KeyPoll:
		switch val {
		case "on", "true", "yes", "1":
			return "on", nil
		case "off", "false", "no", "0":
			return "off", nil
		}
		return "", fmt.Errorf("%s is on or off", key)
	case KeyColors:
		switch val {
		case "auto", "dark", "light", "none":
			return val, nil
		}
		return "", fmt.Errorf("%s is auto, dark, light or none", key)
	case KeyUpdateCheck:
		switch val {
		case UpdateAsk, UpdateOn, UpdateOff:
			return val, nil
		case "yes", "true":
			return UpdateOn, nil
		case "no", "false":
			return UpdateOff, nil
		}
		return "", fmt.Errorf("%s is ask, on or off", key)
	case KeyPollTimeout:
		return normInt(key, val, MinPollTimeoutMS, MaxPollTimeoutMS)
	case KeyPollParallel:
		return normInt(key, val, MinPollParallel, MaxPollParallel)
	}
	return "", fmt.Errorf("unknown setting %q", key)
}

func normInt(key, val string, lo, hi int) (string, error) {
	n, err := strconv.Atoi(val)
	if err != nil || n < lo || n > hi {
		return "", fmt.Errorf("%s is a number from %d to %d", key, lo, hi)
	}
	return strconv.Itoa(n), nil
}

// Store reads and writes the settings file of a state folder.
type Store struct {
	Dir string // the state folder (state.Cameras.Base)
	Dry bool   // a rehearsal never writes
}

func (s Store) path() string { return filepath.Join(s.Dir, File) }

func (s Store) raw() map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(s.path())
	if err != nil || len(b) > 16<<10 {
		return m
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(l, "\r"), "=")
		if ok && !strings.HasPrefix(k, "#") {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

// Load returns the settings: file values that are valid, defaults for the rest.
func (s Store) Load() Settings {
	out := Defaults()
	m := s.raw()
	if v, err := Normalize(KeyPoll, m[KeyPoll]); err == nil {
		out.Poll = v == "on"
	}
	if v, err := Normalize(KeyUpdateCheck, m[KeyUpdateCheck]); err == nil {
		out.UpdateCheck = v
	}
	if v, err := Normalize(KeyColors, m[KeyColors]); err == nil {
		out.Colors = v
	}
	if n, err := strconv.Atoi(m[KeyPollTimeout]); err == nil {
		out.PollTimeout = time.Duration(min(max(n, MinPollTimeoutMS), MaxPollTimeoutMS)) * time.Millisecond
	}
	if n, err := strconv.Atoi(m[KeyPollParallel]); err == nil {
		out.PollParallel = min(max(n, MinPollParallel), MaxPollParallel)
	}
	return out
}

// Get returns the canonical value of one key as Load sees it.
func (s Store) Get(key string) (string, error) {
	l := s.Load()
	switch key {
	case KeyPoll:
		if l.Poll {
			return "on", nil
		}
		return "off", nil
	case KeyPollTimeout:
		return strconv.Itoa(int(l.PollTimeout / time.Millisecond)), nil
	case KeyPollParallel:
		return strconv.Itoa(l.PollParallel), nil
	case KeyUpdateCheck:
		return l.UpdateCheck, nil
	case KeyColors:
		return l.Colors, nil
	}
	return "", fmt.Errorf("unknown setting %q", key)
}

// Set validates and writes one key (the other keys of the file are kept). Nothing is written in a
// rehearsal. A setting change is a rare, user-made event, so the write is the only one.
func (s Store) Set(key, val string) error {
	v, err := Normalize(key, val)
	if err != nil {
		return err
	}
	if s.Dry {
		return nil
	}
	m := s.raw()
	m[key] = v
	return s.write(m)
}

func (s Store) write(m map[string]string) error {
	var keys []string
	for k := range m {
		if k != "" && !strings.ContainsAny(k, "=\n\r") && !strings.ContainsAny(m[k], "\n\r") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k + "=" + m[k] + "\n")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return fsutil.AtomicWrite(s.path(), []byte(sb.String()), 0o600)
}

// Reset removes one key (back to its default).
func (s Store) Reset(key string) error {
	known := false
	for _, k := range Keys() {
		known = known || k.Key == key
	}
	if !known {
		return fmt.Errorf("unknown setting %q", key)
	}
	if s.Dry {
		return nil
	}
	m := s.raw()
	delete(m, key)
	return s.write(m)
}
