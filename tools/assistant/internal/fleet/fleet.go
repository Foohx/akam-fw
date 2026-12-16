// Package fleet is the data behind the home screen and the camera screen: one Row per known
// camera (what the state folder remembers, the age of the last backup) and a bounded, local-only,
// never-blocking probe that tells which cameras answer now.
//
// Load reads files only. Probe is the only part that touches the network: it dials the camera's
// SSH or RTSP port on a private address, with the timeout and parallelism of the assistant settings
// (internal/prefs), and reports through a channel so a screen can draw first and fill in later.
package fleet

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backups"
	"github.com/Foohx/akam-fw/tools/assistant/internal/prefs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/state"
)

// Reach is what is known about a camera being on the network now.
type Reach int

const (
	Unknown  Reach = iota // not probed (probing off, or not yet)
	Checking              // a probe is running
	Online
	Offline
)

// Row is one camera of the home screen.
type Row struct {
	Name  string // the camera name ("default" for the first one)
	Model string // camera_model of its state, "" when not recorded yet
	IP    string // camera_ip, "" when never found
	Kind  string // "akam", "stock" or "" (not known)

	// Version is the Akam version recorded the last time the camera was seen ("" when unknown,
	// always "" for a camera still on its original firmware). It is what was last seen, not a
	// live reading: SeenAt says when.
	Version string
	SeenAt  time.Time

	HasBackup   bool
	LastBackup  time.Time // date of the newest backup, zero when none
	BackupCount int
	BackupDir   string // folder of the newest backup

	Reach Reach
	RTT   time.Duration // round trip of the probe, when Online
}

// Original reports a camera that still runs its original firmware.
func (r Row) Original() bool { return r.Kind == "stock" }

// VersionLabel is what the screens show for the installed version: the version when known,
// "original" for the camera's own firmware, "unknown" otherwise.
func (r Row) VersionLabel() string {
	switch {
	case r.Original():
		return "original"
	case r.Version != "":
		return r.Version
	}
	return "unknown"
}

// BackupAge is the time since the newest backup, and false when there is none.
func (r Row) BackupAge(now time.Time) (time.Duration, bool) {
	if !r.HasBackup {
		return 0, false
	}
	if d := now.Sub(r.LastBackup); d > 0 {
		return d, true
	}
	return 0, true
}

// Load builds the rows of every known camera (oldRoots: other backup folders that are still listed) from the state folder and the backup folder
// (backupRoot: the folder that holds "Akam backups"; "" skips the backup lookup). Files only, no
// network, nothing written.
func Load(cams *state.Cameras, backupRoot string, oldRoots ...string) []Row {
	var rows []Row
	for _, name := range cams.Known() {
		s := cams.ReadSeen(name)
		r := Row{
			Name: name, IP: s.IP, Kind: s.Kind, Version: s.FW, SeenAt: s.At,
			Model: cams.ReadKey(name, "camera_model"),
		}
		if r.Kind == "stock" {
			r.Version = ""
		}
		if backupRoot != "" {
			// the backup folder, then the folders the user left backups in (they stay listed)
			for _, root := range append([]string{backupRoot}, oldRoots...) {
				for _, b := range backups.Scan(root, name) {
					r.BackupCount++
					if !r.HasBackup || b.Date.After(r.LastBackup) {
						r.HasBackup, r.LastBackup, r.BackupDir = true, b.Date, b.Dir
					}
				}
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// Result is the answer of the probe for one row.
type Result struct {
	Index int // index in the rows given to Probe
	Reach Reach
	RTT   time.Duration
}

// Apply writes a probe result in the rows (out-of-range or stale indexes are ignored).
func Apply(rows []Row, res Result) {
	if res.Index >= 0 && res.Index < len(rows) {
		rows[res.Index].Reach, rows[res.Index].RTT = res.Reach, res.RTT
	}
}

// Ports tried, in order: SSH, then RTSP (the two services every Akam camera keeps on).
var Ports = []string{"22", "554"}

// Dialer opens a TCP connection; net.Dialer.DialContext fits.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// LocalAddr reports whether ip is an address to probe: a literal IPv4/IPv6 on the local network
// (private, loopback or link-local). Hostnames and public addresses are never probed, so opening
// the home screen cannot reach the internet or trigger a DNS lookup.
func LocalAddr(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

// Probe looks for the cameras of rows in the background and returns at once. Results arrive on the
// returned channel, which is buffered for every row (a screen that goes away does not block the
// probers) and closed when all are done or ctx is cancelled. Rows without a local address are not
// probed (no result). With probing off in s, the channel is closed empty. Each camera gets at most
// s.PollTimeout in total; at most s.PollParallel run at once; the whole probe is also bounded by a
// deadline derived from those, so it always ends.
func Probe(ctx context.Context, rows []Row, s prefs.Settings, dial Dialer) <-chan Result {
	var targets []int
	if s.Poll {
		for i, r := range rows {
			if LocalAddr(r.IP) {
				targets = append(targets, i)
			}
		}
	}
	out := make(chan Result, len(targets))
	if len(targets) == 0 {
		close(out)
		return out
	}
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	par := min(max(s.PollParallel, 1), len(targets))
	to := s.PollTimeout
	if to <= 0 {
		to = prefs.DefaultPollTimeoutMS * time.Millisecond
	}
	rounds := (len(targets) + par - 1) / par
	total := time.Duration(rounds)*to + time.Second
	ctx, cancel := context.WithTimeout(ctx, total)
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	for _, i := range targets {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if ctx.Err() != nil {
				return
			}
			r := probeOne(ctx, i, rows[i].IP, to, dial)
			if r.Reach == Offline && ctx.Err() != nil {
				return // cancelled, not a verdict
			}
			out <- r
		}(i)
	}
	go func() { wg.Wait(); cancel(); close(out) }()
	return out
}

func probeOne(ctx context.Context, i int, ip string, to time.Duration, dial Dialer) Result {
	cctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	for _, p := range Ports {
		t0 := time.Now()
		c, err := dial(cctx, "tcp", net.JoinHostPort(ip, p))
		if err == nil {
			_ = c.Close()
			return Result{i, Online, time.Since(t0)}
		}
		if cctx.Err() != nil {
			break
		}
	}
	return Result{i, Offline, 0}
}
