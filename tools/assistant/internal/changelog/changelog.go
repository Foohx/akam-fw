// Package changelog keeps the change log of one camera on this computer: who changed which setting, and
// when. One JSON line per change in changes.jsonl (0600, in the camera's state folder), rotated at 256 KiB
// (the older half stays in changes.jsonl.1). A secret never reaches the file: the line says the setting
// "changed" and nothing else.
//
// Changes made elsewhere (Home Assistant, the API, the button) are found by comparing what the camera
// reports with a snapshot of the values the assistant last wrote or saw (changes.snapshot, secrets kept
// as hashes). The first contact only takes the snapshot: it never invents an outside change.
package changelog

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
)

// Files of the log in the state folder of the camera.
const (
	File     = "changes.jsonl"
	Snapshot = "changes.snapshot"
)

// RotateAt is the size at which the log is rotated.
const RotateAt = 256 << 10

// Sources of a change.
const (
	SrcAssistant = "assistant"
	SrcInstall   = "install"
	SrcSD        = "sd card"
	SrcOutside   = "outside"
)

// Entry is one change.
type Entry struct {
	T       time.Time `json:"t"`
	Setting string    `json:"setting"`
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
	Secret  bool      `json:"secret,omitempty"` // the values are not kept
	Source  string    `json:"source"`
	Where   string    `json:"where,omitempty"` // "Control", "Options", "install"
}

var secretName = regexp.MustCompile(`(?i)(psk|pass|secret|token|auth|private|credential|hash|(^|[._-])key($|[._-]))`)

// IsSecret reports a setting whose value must never be written down.
func IsSecret(setting string) bool { return secretName.MatchString(setting) }

func tidy(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r >= 0x20 && r != 0x7f && sb.Len() < 120 {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// Log is the log of one camera.
type Log struct {
	Dir string // the state folder of the camera
	Dry bool   // a rehearsal writes nothing
	Now func() time.Time
}

func (l Log) now() time.Time {
	if l.Now != nil {
		return l.Now().UTC()
	}
	return time.Now().UTC()
}

func (l Log) path(n string) string { return filepath.Join(l.Dir, n) }

// Record appends a change made by the assistant (or another source) and updates the snapshot. A secret
// keeps no value. From is taken from the snapshot when the caller does not know it.
func (l Log) Record(e Entry) error {
	e.Setting = tidy(e.Setting)
	if e.Setting == "" {
		return nil
	}
	if e.T.IsZero() {
		e.T = l.now()
	}
	if e.Source == "" {
		e.Source = SrcAssistant
	}
	snap := l.loadSnap()
	sent := e.To // a secret keeps no value in the entry, only its hash in the snapshot
	if IsSecret(e.Setting) {
		e.Secret, e.From, e.To = true, "", ""
	} else {
		e.From, e.To = tidy(e.From), tidy(e.To)
		if old, ok := snap[e.Setting]; ok && e.From == "" && !strings.HasPrefix(old, "#") {
			e.From = old
		}
	}
	if l.Dry {
		return nil
	}
	if err := l.append(e); err != nil {
		return err
	}
	if snap != nil {
		if !e.Secret {
			sent = e.To
		}
		snap[e.Setting] = snapValue(e.Setting, sent, e.Secret)
		return l.saveSnap(snap)
	}
	return nil
}

func snapValue(setting, v string, secret bool) string {
	if secret {
		h := sha256.Sum256([]byte(setting + "\x00" + strings.TrimSpace(v)))
		return "#" + hex.EncodeToString(h[:8])
	}
	return tidy(v)
}

// canon is the form two values of the same setting are compared in: what the assistant sent ("on", "true",
// " 5 ") and what the camera reads back ("1", "5") must be the same, or every write would be reported as an
// outside change. Spaces are trimmed and collapsed, the boolean words become 1 and 0 (as camopt writes them),
// and a number is written in its shortest form. A hash (secret) is left alone.
func canon(v string) string {
	if strings.HasPrefix(v, "#") {
		return v
	}
	v = strings.Join(strings.Fields(v), " ")
	switch strings.ToLower(v) {
	case "1", "on", "true", "yes":
		return "1"
	case "0", "off", "false", "no":
		return "0"
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return v
}

func (l Log) append(e Entry) error {
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Stat(l.path(File)); err == nil && fi.Size() >= RotateAt {
		_ = os.Remove(l.path(File + ".1"))
		if err := os.Rename(l.path(File), l.path(File+".1")); err != nil {
			return err
		}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(l.path(File), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// Read returns the entries, newest first. Lines that are not valid are skipped.
func (l Log) Read() []Entry {
	var all []Entry
	for _, n := range []string{File + ".1", File} {
		f, err := os.Open(l.path(n))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(io.LimitReader(f, 2*RotateAt))
		sc.Buffer(make([]byte, 0, 4096), 64<<10)
		for sc.Scan() {
			var e Entry
			if json.Unmarshal(sc.Bytes(), &e) == nil && e.Setting != "" && !e.T.IsZero() {
				e.Setting, e.From, e.To, e.Where = tidy(e.Setting), tidy(e.From), tidy(e.To), tidy(e.Where)
				if IsSecret(e.Setting) {
					e.Secret, e.From, e.To = true, "", ""
				}
				all = append(all, e)
			}
		}
		f.Close()
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].T.After(all[j].T) })
	return all
}

func (l Log) loadSnap() map[string]string {
	b, err := os.ReadFile(l.path(Snapshot))
	if err != nil {
		return nil
	}
	var m map[string]string
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func (l Log) saveSnap(m map[string]string) error {
	b, _ := json.Marshal(m)
	return fsutil.AtomicWrite(l.path(Snapshot), b, 0o600)
}

// Observe compares what the camera reports now (setting to value) with the snapshot. The first time
// (no snapshot) it only takes the snapshot. A value that differs from the snapshot is logged as an
// outside change; a setting the snapshot has never seen is added without a line.
func (l Log) Observe(current map[string]string) ([]Entry, error) {
	if l.Dry {
		return nil, nil
	}
	snap := l.loadSnap()
	next := map[string]string{}
	var found []Entry
	for k, v := range current {
		k = tidy(k)
		if k == "" {
			continue
		}
		secret := IsSecret(k)
		sv := snapValue(k, v, secret)
		next[k] = sv
		old, seen := snap[k]
		if snap == nil || !seen || old == sv || canon(old) == canon(sv) {
			continue
		}
		e := Entry{T: l.now(), Setting: k, Source: SrcOutside, Secret: secret}
		if !secret {
			e.From, e.To = tidy(old), tidy(v)
		}
		found = append(found, e)
	}
	for k, v := range snap { // settings not reported this time keep their last known value
		if _, ok := next[k]; !ok {
			next[k] = v
		}
	}
	for _, e := range found {
		if err := l.append(e); err != nil {
			return found, err
		}
	}
	return found, l.saveSnap(next)
}

// Filter keeps the entries of one setting (a substring, case-insensitive) and/or one source ("" = all).
func Filter(es []Entry, setting, source string) []Entry {
	var out []Entry
	for _, e := range es {
		if setting != "" && !strings.Contains(strings.ToLower(e.Setting), strings.ToLower(setting)) {
			continue
		}
		if source != "" && e.Source != source {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Since keeps the entries at or after t.
func Since(es []Entry, t time.Time) []Entry {
	var out []Entry
	for _, e := range es {
		if !e.T.Before(t) {
			out = append(out, e)
		}
	}
	return out
}

// Change is how a screen or a CSV shows the change: "50 -> 62", or "changed (value hidden)".
func (e Entry) Change(arrow string) string {
	switch {
	case e.Secret:
		return "changed (value hidden)"
	case e.From == "" && e.To == "":
		return "changed"
	case e.From == "":
		return "set to " + e.To
	}
	return e.From + " " + arrow + " " + e.To
}

// WriteCSV writes entries as CSV (time in UTC, RFC 3339). A cell that starts like a formula is quoted
// with a leading apostrophe so a spreadsheet does not run it.
func WriteCSV(w io.Writer, es []Entry) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"time", "setting", "from", "to", "source", "where"})
	safe := func(s string) string {
		if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
			return "'" + s
		}
		return s
	}
	for _, e := range es {
		_ = cw.Write([]string{e.T.UTC().Format(time.RFC3339), safe(e.Setting), safe(e.From), safe(e.To), e.Source, safe(e.Where)})
	}
	cw.Flush()
	return cw.Error()
}

// WriteJSON writes entries as a JSON array, one per line.
func WriteJSON(w io.Writer, es []Entry) error {
	if len(es) == 0 {
		_, err := io.WriteString(w, "[]\n")
		return err
	}
	io.WriteString(w, "[\n")
	for i, e := range es {
		b, _ := json.Marshal(e)
		sep := ","
		if i == len(es)-1 {
			sep = ""
		}
		if _, err := io.WriteString(w, "  "+string(b)+sep+"\n"); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "]\n")
	return err
}
