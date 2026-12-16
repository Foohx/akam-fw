package cli_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	gossh "golang.org/x/crypto/ssh"

	"github.com/Foohx/akam-fw/tools/assistant/internal/audio"
	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/cli"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/nativeapp/sdcard"
	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testfake"
)

// env is one test world: a fake camera, a private HOME and state directory, a fresh SSH key.
type env struct {
	t *testing.T
	// dialTimedOut counts blocked dials (countDial) that ended by their own deadline instead of a cancellation.
	dialTimedOut atomic.Int32
	cam          *testfake.Camera
	state        string
	home         string
	key          string
	// capture is the fake microphone/converter; nil means "no tool installed" (nothing is run).
	capture *fakeCapture
	pass    string // AKAM_RTSP_PASSWORD for the next run (the program removes it from its environment)
	// flashTest allows the reflash commands (flash_tool upload, start) in the safety check of the
	// received commands; reboot, power-off and friends stay forbidden.
	flashTest bool
	http      *kit.Client // the client of get-kit (a test server's), nil: none
	sd        sdcard.Backend
	disc      cli.DiscoverHooks // the network of the discovery tests (fake addresses mapped to the fake camera)
	srcRoot   string            // the fake source checkout of `build` (buildcmd_test.go), "": none
	api2k     *testfake.API2K   // the fake signed API of a 2K (rot2kopts_test.go), nil: none
}

type fakeCapture struct {
	mu        sync.Mutex
	micPCM    []byte // raw s16le the "microphone" delivers
	convPCM   []byte
	closed    int
	micCalls  int
	convCalls int
}

type closer struct {
	io.Reader
	f *fakeCapture
}

func (c closer) Close() error { c.f.mu.Lock(); c.f.closed++; c.f.mu.Unlock(); return nil }

func (f *fakeCapture) stats() (mic, closed, conv int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.micCalls, f.closed, f.convCalls
}

func (f *fakeCapture) Mic(_ context.Context, _ int) (io.ReadCloser, error) {
	f.mu.Lock()
	f.micCalls++
	f.mu.Unlock()
	return closer{bytes.NewReader(f.micPCM), f}, nil
}

func (f *fakeCapture) Convert(_ context.Context, _ string) (io.ReadCloser, error) {
	f.mu.Lock()
	f.convCalls++
	f.mu.Unlock()
	return closer{bytes.NewReader(f.convPCM), f}, nil
}

var _ audio.Capturer = (*fakeCapture)(nil)

// issuedClosed holds every port freeClosedPort handed out in this process. A closed port is free for the kernel to give
// out again, and on a busy runner it does: a later listen (or freeClosedPort) got the very same number, so a port a test
// meant to be closed (ONVIF) was open because another one (telnet) had been opened on it. Both helpers skip these numbers.
var (
	issuedMu     sync.Mutex
	issuedClosed = map[int]bool{}
)

// listenFresh opens a loopback listener on a port freeClosedPort has not issued (colliding ones are held until it is found,
// so the kernel cannot hand them out again).
func listenFresh(t *testing.T) net.Listener {
	t.Helper()
	var held []net.Listener
	defer func() {
		for _, h := range held {
			h.Close()
		}
	}()
	for range 200 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		issuedMu.Lock()
		dup := issuedClosed[ln.Addr().(*net.TCPAddr).Port]
		issuedMu.Unlock()
		if !dup {
			return ln
		}
		held = append(held, ln)
	}
	t.Fatal("no loopback port that was not already issued as closed")
	return nil
}

func freeClosedPort(t *testing.T) string {
	ln := listenFresh(t)
	p := ln.Addr().(*net.TCPAddr).Port
	issuedMu.Lock()
	issuedClosed[p] = true
	issuedMu.Unlock()
	ln.Close()
	return itoa(p)
}

func itoa(n int) string {
	var b [12]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	return string(b[i:])
}

func newEnv(t *testing.T, opts ...func(*testfake.Options)) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{t: t, state: filepath.Join(root, "state"), home: filepath.Join(root, "home")}
	if err := os.MkdirAll(e.home, 0o700); err != nil {
		t.Fatal(err)
	}
	// The home screen probes the known cameras by default; the tests turn it off and the ones about
	// the probe turn it on again (e.setPoll).
	e.setPoll(false)
	e.key = filepath.Join(e.home, ".ssh", "akam")
	if err := camssh.GenerateKey(e.key, "akam", nil); err != nil {
		t.Fatal(err)
	}
	pubBytes, _ := os.ReadFile(e.key + ".pub")
	pub, _, _, _, err := gossh.ParseAuthorizedKey(pubBytes)
	if err != nil {
		t.Fatal(err)
	}
	fo := testfake.Options{AuthorizedKey: pub}
	for _, o := range opts {
		o(&fo)
	}
	e.cam = testfake.New(t, fo)
	realDisksBefore := cli.RealDiskUses()
	t.Cleanup(func() {
		if n := cli.RealDiskUses() - realDisksBefore; n != 0 {
			t.Errorf("the real disk layer was asked for %d times: this test must supply a fake card backend (Hooks.SD)", n)
		}
	})
	// A 1080p install that has the API key of this PC (the normal case); a test of the first enrolment calls noAPIKey.
	e.provisionAPIKey()
	t.Setenv("HOME", e.home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("AKAM_STATE_DIR", "")
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("AKAM_FORCE_TTY", "1")
	t.Setenv("AKAM_PORT_SSH", itoa(e.cam.SSHPort()))
	t.Setenv("AKAM_PORT_RTSP", itoa(e.cam.RTSPPort()))
	t.Setenv("AKAM_PORT_CTL", freeClosedPort(t)) // the text port is closed to the network by default (openCtlPort: the opt-in, or an older image)
	t.Setenv("AKAM_PORT_TELNET", freeClosedPort(t))
	t.Setenv("AKAM_RTSP_PASSWORD", "")
	t.Setenv("AKAM_TALK_CAPTURE_CMD", "")
	t.Setenv("AKAM_TALK_UNPACED", "1")
	t.Cleanup(func() {
		// Safety rule on every command the camera ever received: no reboot, power-off, flash write.
		bad := regexp.MustCompile(`(?i)\b(reboot|poweroff|halt|shutdown|init\s+[0-6])\b|watchdog|flash_tool|of=/dev/`)
		if e.flashTest {
			bad = regexp.MustCompile(`(?i)\b(reboot|poweroff|halt|shutdown|init\s+[0-6]|telinit|killall|kill)\b|watchdog|of=/dev/|\bsysrq\b`)
		}
		for _, c := range e.cam.Commands() {
			if e.flashTest && strings.HasPrefix(c, "busy=0\nfor f in /tmp/akam_reflash/") {
				continue // the camera-side "is a worker alive" probe (kill -0), checked by name in flashcmds_test.go
			}
			if bad.MatchString(c) {
				t.Errorf("the camera received a forbidden command: %s", c)
			}
		}
	})
	return e
}

// provisionAPIKey gives the fake camera an admin key named "assistant" and this PC its file, as the first enrolment leaves them.
func (e *env) provisionAPIKey() {
	e.t.Helper()
	k, err := e.cam.NewAPIKey("assistant", "admin")
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.MkdirAll(e.state, 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.state, "api_key"), []byte(k.ID+":"+hex.EncodeToString(k.Secret)+"\n"), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// openCtlPort makes the text port 8091 of the fake reachable from the network: the LAN opt-in, or an image from before it was closed
// (what discovery reads the firmware version and the host name from).
func (e *env) openCtlPort() {
	e.t.Helper()
	e.t.Setenv("AKAM_PORT_CTL", itoa(e.cam.CtlPort()))
}

// copyAPIKey puts the key of this PC into the state folder of a named camera (the key is per camera folder).
func (e *env) copyAPIKey(dir string) {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.state, "api_key"))
	if err != nil {
		return // a test without a key
	}
	if err := os.WriteFile(filepath.Join(dir, "api_key"), b, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// noAPIKey is an install made before the API key existed: the camera has no key and this PC has no file.
func (e *env) noAPIKey() {
	e.t.Helper()
	e.cam.RevokeAPIKeys()
	if err := os.Remove(filepath.Join(e.state, "api_key")); err != nil && !errors.Is(err, os.ErrNotExist) {
		e.t.Fatal(err)
	}
}

// base are the options every run gets: no colour, this state, this key, this camera, its pinned key.
func (e *env) base() []string {
	return []string{"--no-color", "--state-dir", e.state, "--ip", "127.0.0.1", "--identity", e.key,
		"--trust-new-host-key", e.cam.HostFingerprint()}
}

type result struct {
	out, err string
	rc       int
}

func (e *env) hooks() cli.Hooks {
	h := cli.Hooks{
		// nothing from the host: no ffmpeg, no arecord, no pactl
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	}
	if e.capture != nil {
		h.Capture = e.capture
	}
	h.HTTP = e.http
	h.SourceRoot = e.srcRoot
	h.SD = e.sd
	if h.SD == nil {
		h.SD = noDisks{} // a test never lists or touches the real disks of the machine it runs on
	}
	h.Discover = e.disc
	h.CamAPI = func(_ string, k akamapi.Key) *akamapi.Client { return e.cam.APIClient(k) }
	if e.api2k != nil {
		h.CamAPI = func(string, akamapi.Key) *akamapi.Client { return e.api2k.Client() }
	}
	return h
}

// run runs the program with the base options followed by args; stdin is the scripted input.
func (e *env) run(stdin string, args ...string) result {
	return e.runRaw(stdin, append(e.base(), args...)...)
}

// runVersion is run with another program version (get-kit's default release depends on it).
func (e *env) runVersion(version string, args ...string) result {
	return e.runRawVersion(version, "", append(e.base(), args...)...)
}

func (e *env) runRaw(stdin string, argv ...string) result {
	return e.runRawVersion("test", stdin, argv...)
}

func (e *env) runRawVersion(version, stdin string, argv ...string) result {
	if e.pass != "" {
		os.Setenv("AKAM_RTSP_PASSWORD", e.pass)
	}
	var out, errb bytes.Buffer
	rc := cli.Run(argv, cli.Streams{In: strings.NewReader(stdin), Out: &out, Err: &errb}, version, e.hooks())
	return result{out.String(), errb.String(), rc}
}

func (e *env) readState(key string) string {
	b, _ := os.ReadFile(filepath.Join(e.state, "state"))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			return v
		}
	}
	return ""
}

func (e *env) writeState(content string) {
	if err := os.MkdirAll(e.state, 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.state, "state"), []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) logText() string {
	b, _ := os.ReadFile(filepath.Join(e.state, "akam.log"))
	return string(b)
}

func (e *env) needHelpers() {
	if !testfake.HelpersAvailable() {
		e.t.Skip("skip: the camera helper scripts cannot run here (no POSIX sh)")
	}
}

func contains(t *testing.T, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			t.Errorf("output lacks %q:\n%s", sub, s)
		}
	}
}

func notContains(t *testing.T, s string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if sub != "" && strings.Contains(s, sub) {
			t.Errorf("output must not contain %q:\n%s", sub, s)
		}
	}
}

func expectRC(t *testing.T, r result, rc int) {
	t.Helper()
	if r.rc != rc {
		t.Fatalf("exit status %d, want %d\nstdout:\n%s\nstderr:\n%s", r.rc, rc, r.out, r.err)
	}
}

func hashOf(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// listen opens a loopback TCP port that accepts and drops connections, until the test ends.
func listen(t *testing.T) int {
	t.Helper()
	ln := listenFresh(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	return ln.Addr().(*net.TCPAddr).Port
}

// noDisks is the card backend of every test that did not bring its own: no card, nothing can be written.
type noDisks struct{}

func (noDisks) List() []sdcard.Candidate { return nil }
func (noDisks) Check(string) (*sdcard.Candidate, error) {
	return nil, errors.New("no disks in a test")
}
func (noDisks) NeedsElevation(*sdcard.Candidate) bool { return false }
func (noDisks) Prepare(*sdcard.Candidate, []sdcard.File, sdcard.VerifySpec) ([]string, error) {
	return nil, errors.New("no disks in a test")
}
func (noDisks) Wipe(*sdcard.Candidate) error { return errors.New("no disks in a test") }

// setPoll writes the assistant setting "poll" (probing of the known cameras when the home screen opens).
func (e *env) setPoll(on bool) {
	e.t.Helper()
	if err := os.MkdirAll(e.state, 0o700); err != nil {
		e.t.Fatal(err)
	}
	v := "off"
	if on {
		v = "on"
	}
	if err := os.WriteFile(filepath.Join(e.state, "settings"), []byte("poll="+v+"\n"), 0o600); err != nil {
		e.t.Fatal(err)
	}
}
