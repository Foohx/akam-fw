package cli

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// akam wifi add | list | remove: change the Wi-Fi network of an installed camera (1080p and Rotatable 2K) while it is
// still online. The work is done by akam_wifi.sh, sent to the camera's RAM like the other helpers (akam_authkeys.sh):
// it edits the camera's wpa_supplicant file atomically, keeps the networks that are already there, and arms a
// dead-man: unless this computer proves it can still reach the camera and sends `confirm`, the camera puts the old
// file back by itself. The SSID and the password go on the SSH channel's standard input only (the SSID in hex plus its
// text, to match the file whatever the characters), never in a command line, a log or the state file.

const (
	wifiSSIDMax = 32
	wifiPassMin = 8
	wifiPassMax = 63
)

// The fixed command lines of the helper (allow-listed one by one in remote.go).
const (
	remoteWifiPut         = "cat > /tmp/akam_wifi.sh.new && mv -f /tmp/akam_wifi.sh.new /tmp/akam_wifi.sh" // never truncate the file the dead-man timer runs from
	remoteWifiList        = "sh /tmp/akam_wifi.sh list"
	remoteWifiAdd         = "sh /tmp/akam_wifi.sh add"
	remoteWifiRemove      = "sh /tmp/akam_wifi.sh remove"
	remoteWifiRemoveForce = "sh /tmp/akam_wifi.sh remove-force"
	remoteWifiConfirm     = "sh /tmp/akam_wifi.sh confirm"
)

// wifiSettle is how long the change is given to show (the link may blink while wpa_supplicant reloads its file) before
// this computer checks that the camera still answers; wifiRetry is the pause between two tries to reach it again.
var (
	wifiSettle = 6 * time.Second
	wifiRetry  = 3 * time.Second
)

// wifiNetCommands are the words of `akam wifi` served here (on a 2K the others, show/country/band, stay the API ones).
var wifiNetCommands = map[string]bool{"add": true, "list": true, "remove": true}

type wifiNet struct {
	SSID     string // decoded text
	Priority string
	Current  bool
}

type wifiList struct {
	Nets    []wifiNet
	Current string // "", "none" or "unknown" or the SSID
	Pending bool
}

func wifiSSIDValid(s string) bool {
	if s == "" || len(s) > wifiSSIDMax {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// wifiPassValid: 8 to 63 printable ASCII characters, or exactly 64 hexadecimal digits (a raw key).
func wifiPassValid(p string) bool {
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] > 0x7e {
			return false
		}
	}
	if len(p) == 64 {
		_, err := hex.DecodeString(p)
		return err == nil
	}
	return len(p) >= wifiPassMin && len(p) <= wifiPassMax
}

// wifiPSK is the WPA-PSK key of a passphrase: PBKDF2-HMAC-SHA1, 4096 rounds, 32 bytes, the SSID as salt (IEEE 802.11i
// appendix H.4), as 64 lowercase hex digits. A passphrase that already is 64 hex digits is a raw key and goes as it is.
// Only this key is sent to the camera and written to its file, so no character of a passphrase (a quote, a '#') can
// break the file and the clear password never reaches the camera.
func wifiPSK(pass, ssid string) (string, error) {
	if len(pass) == 64 {
		if _, err := hex.DecodeString(pass); err == nil {
			return strings.ToLower(pass), nil
		}
	}
	k, err := pbkdf2.Key(sha1.New, pass, []byte(ssid), 4096, 32)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(k), nil
}

// wifiDecode turns the ssid value of the file ("text" or hex digits) into text.
func wifiDecode(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return v[1 : len(v)-1]
	}
	if b, err := hex.DecodeString(v); err == nil && len(b) > 0 {
		return string(b)
	}
	return v
}

func parseWifiList(out string) wifiList {
	var l wifiList
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "CURRENT="):
			l.Current = strings.TrimPrefix(line, "CURRENT=")
		case strings.HasPrefix(line, "PENDING=yes"):
			l.Pending = true
		case strings.HasPrefix(line, "NET="):
			rest := strings.TrimPrefix(line, "NET=")
			i := strings.LastIndex(rest, " PRIORITY=")
			if i < 0 {
				continue
			}
			l.Nets = append(l.Nets, wifiNet{SSID: wifiDecode(rest[:i]), Priority: rest[i+len(" PRIORITY="):]})
		}
	}
	for i := range l.Nets {
		l.Nets[i].Current = l.Current != "" && l.Current != "none" && l.Current != "unknown" && l.Nets[i].SSID == l.Current
	}
	return l
}

// wifiWord is the result word (WIFI=...) the helper printed, "" when it printed none; deadman is its DEADMAN=seconds.
func wifiWord(out string) (word string, deadman int) {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "WIFI="); ok {
			word = v
		}
		if v, ok := strings.CutPrefix(l, "DEADMAN="); ok {
			deadman, _ = strconv.Atoi(v)
		}
	}
	return
}

// wifiPut sends the helper to the camera's RAM.
func (a *App) wifiPut(c *camssh.Client) error {
	body, err := a.embeddedScript("akam_wifi.sh")
	if err != nil {
		return err
	}
	res, err := a.run(c, remoteWifiPut, bytes.NewReader(body), "upload akam_wifi.sh to /tmp (temp file, then mv)")
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return fmt.Errorf("the copy of the helper to the camera's RAM failed (status %d)", res.Status)
	}
	return nil
}

func (a *App) cmdWifiNet(args []string) error {
	switch args[0] {
	case "list":
		return a.wifiListCmd(args[1:])
	case "add":
		return a.wifiAddCmd(args[1:])
	default:
		return a.wifiRemoveCmd(args[1:])
	}
}

func (a *App) wifiConnect() (*camssh.Client, string, error) {
	ip, err := a.camNeedIP()
	if err != nil {
		return nil, "", err
	}
	if a.UI.Dry() {
		return nil, ip, nil
	}
	c, err := a.connectTools(ip)
	if err != nil {
		return nil, ip, err
	}
	return c, ip, nil
}

func (a *App) wifiReadList(c *camssh.Client) (wifiList, error) {
	if err := a.wifiPut(c); err != nil {
		return wifiList{}, a.UI.Fail("cannot send the Wi-Fi helper to the camera: "+err.Error(), "nothing was changed.")
	}
	res, err := a.run(c, remoteWifiList, nil, "")
	if err != nil {
		return wifiList{}, a.UI.Fail(err.Error(), "")
	}
	out := string(res.Stdout)
	if w, _ := wifiWord(out); w == "NO_CONF" || res.Status != 0 {
		return wifiList{}, a.UI.Fail("the camera has no saved Wi-Fi network to change.",
			"a wired camera, or one that was never set up for Wi-Fi: see docs/troubleshooting.md.")
	}
	return parseWifiList(out), nil
}

func (a *App) wifiListCmd(args []string) error {
	if len(args) > 0 {
		return usageErr(fmt.Sprintf("akam: wifi list takes no argument (see %s help)", Prog))
	}
	a.banner("Wi-Fi networks of the camera")
	c, _, err := a.wifiConnect()
	if err != nil {
		return err
	}
	if c == nil {
		a.UI.Say("  WOULD run over SSH on the camera: " + remoteWifiList + " (read only; passwords are never read or shown)")
		return nil
	}
	defer c.Close()
	l, err := a.wifiReadList(c)
	if err != nil {
		return err
	}
	a.wifiShow(l)
	return nil
}

func (a *App) wifiShow(l wifiList) {
	if len(l.Nets) == 0 {
		a.UI.Say("  No Wi-Fi network is saved on the camera.")
		return
	}
	a.UI.Say("  Wi-Fi networks saved on the camera (passwords are never shown):")
	for _, n := range l.Nets {
		mark := ""
		if n.Current {
			mark = "   (connected)"
		}
		a.UI.Say("    " + ui.Sanitize(n.SSID) + mark)
	}
	switch l.Current {
	case "none":
		a.UI.Say("  The camera is not connected to any of them right now.")
	case "unknown":
		a.UI.Say("  The camera could not say which network it uses (it has no iwconfig or iw to ask the Wi-Fi chip).")
	}
	if l.Pending {
		a.UI.Warn("a Wi-Fi change is waiting for its confirmation on the camera; it undoes itself within a minute if it is not confirmed.")
	}
}

// wifiPassword is the password of the new network: from a file (mode 0600, first line) or typed twice without echo.
func (a *App) wifiPassword(ssid string) (string, error) {
	pw := ""
	if f := a.Opt.PasswordFile; f != "" {
		b, err := readPasswordFile(f)
		if err != nil {
			return "", a.UI.Fail("cannot use the password file: "+err.Error()+".", "it must be a regular file, mode 600 (chmod 600), given with --password-file.")
		}
		pw = strings.TrimRight(strings.SplitN(string(b), "\n", 2)[0], "\r")
		for i := range b {
			b[i] = 0
		}
	} else {
		if !a.UI.Interactive() && !a.UI.Dry() {
			return "", a.UI.Fail("the Wi-Fi password is asked in a terminal.", "run it from a terminal, or give a file (mode 600) with --password-file.")
		}
		p, err := a.UI.Secret(fmt.Sprintf("  Password of %s (not shown):", ui.Sanitize(ssid)))
		if err != nil {
			return "", a.UI.Fail("no input.", "nothing was changed.")
		}
		a.Secrets.Add(p)
		again, err := a.UI.Secret("  Type it again (not shown):")
		if err != nil || again != p {
			return "", a.UI.Fail("the two passwords differ.", "nothing was changed.")
		}
		pw = p
	}
	if pw != "" {
		a.Secrets.Add(pw)
	}
	if !wifiPassValid(pw) {
		return "", a.UI.Fail("the password is not valid for Wi-Fi.", fmt.Sprintf("WPA wants %d to %d printable ASCII characters (or exactly 64 hexadecimal digits); nothing was changed.", wifiPassMin, wifiPassMax))
	}
	return pw, nil
}

// readPasswordFile opens the file ONCE (a symbolic link is refused where the system can), checks the open file is a regular
// file readable by its owner only, then reads it: nothing can be swapped between the check and the read.
func readPasswordFile(path string) ([]byte, error) {
	f, err := openNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("it can be read by other users")
	}
	return io.ReadAll(io.LimitReader(f, 4096))
}

func wifiStdin(ssid string, extra ...string) []byte {
	b := hex.EncodeToString([]byte(ssid)) + "\n" + ssid + "\n"
	for _, e := range extra {
		b += e + "\n"
	}
	return []byte(b)
}

func (a *App) wifiAddCmd(args []string) error {
	if len(args) > 0 {
		return usageErr(fmt.Sprintf("akam: wifi add takes no argument: the network name is asked, or given with --ssid NAME (see %s help)", Prog))
	}
	a.banner("Add a Wi-Fi network to the camera")
	ssid := a.Opt.SSID
	if a.UI.Dry() {
		a.UI.Say("  WOULD ask the network name (SSID) and its password (not shown, never in a command line), then: Add it to the camera? [y/N] (default: No)")
		a.UI.Say("  WOULD send over SSH on the camera: " + remoteWifiAdd + " (SSID and password on stdin); the camera keeps its current network, moves to the new one by itself")
		a.UI.Say("  WOULD then check the camera answers again and run: " + remoteWifiConfirm + " (without it the camera undoes the change by itself)")
		return nil
	}
	if ssid == "" {
		if !a.UI.Interactive() {
			return a.UI.Fail("the network name is asked in a terminal.", "run it from a terminal, or pass --ssid NAME with --password-file FILE.")
		}
		var err error
		if ssid, err = a.UI.Prompt("  Wi-Fi network name (SSID):", ""); err != nil {
			return a.UI.Fail("no input.", "nothing was changed.")
		}
	}
	if !wifiSSIDValid(ssid) {
		return a.UI.Fail("invalid network name.", fmt.Sprintf("use 1 to %d characters, no control character; nothing was changed.", wifiSSIDMax))
	}
	pw, err := a.wifiPassword(ssid)
	if err != nil {
		return err
	}
	c, ip, err := a.wifiConnect()
	if err != nil {
		return err
	}
	defer func() { c.Close() }()
	l, err := a.wifiReadList(c)
	if err != nil {
		return err
	}
	known := false
	for _, n := range l.Nets {
		known = known || n.SSID == ssid
	}
	if known {
		a.UI.Say(fmt.Sprintf("  %s is already saved on the camera: its password will be replaced (same place in the order).", ui.Sanitize(ssid)))
	} else {
		a.UI.Say(fmt.Sprintf("  The camera keeps its current network(s) and will use %s by itself when it cannot find them any more.", ui.Sanitize(ssid)))
	}
	if !a.confirm2K(fmt.Sprintf("Add the network %s to the camera?", ui.Sanitize(ssid))) {
		a.UI.Say("  Left as it was.")
		return nil
	}
	psk, err := wifiPSK(pw, ssid)
	if err != nil {
		return a.UI.Fail("cannot derive the Wi-Fi key: "+err.Error(), "nothing was changed.")
	}
	a.Secrets.Add(psk)
	res, err := a.run(c, remoteWifiAdd, bytes.NewReader(wifiStdin(ssid, psk)), "'"+remoteWifiAdd+"' < SSID and password (not logged)")
	if err != nil {
		return a.UI.Fail(err.Error(), "")
	}
	word, dead := wifiWord(string(res.Stdout))
	switch word {
	case "added", "updated":
	default:
		return a.wifiRefused(word, res.Status)
	}
	if !a.wifiConfirm(&c, ip, dead) {
		return a.UI.Fail("the camera did not come back, or went back to its previous Wi-Fi settings.", "the change is undone by the camera itself; check the password and try again (akam wifi list shows the result).")
	}
	if known {
		a.UI.Good(fmt.Sprintf("  The password of %s was changed and the camera answers: kept.", ui.Sanitize(ssid)))
	} else {
		a.UI.Good(fmt.Sprintf("  %s was added. The camera answers and stays on its current network.", ui.Sanitize(ssid)))
		a.UI.Say("  The password of the new network is only tried when the camera needs that network, so check it by moving the router, or use the same name and password on the new router.")
	}
	a.UI.Say(fmt.Sprintf("  Check the list any time with: %s wifi list", Prog))
	return nil
}

// wifiConfirm: after a change the camera is given a few seconds, then asked to keep it. The same SSH session may have
// died with the link: then the camera is reached again (up to the dead-man window); the change is kept only when
// this computer reaches the camera and the helper still has the change pending.
func (a *App) wifiConfirm(pc **camssh.Client, ip string, deadman int) bool {
	if deadman <= 0 {
		deadman = 90
	}
	t0 := time.Now()
	limit := time.Duration(deadman)*time.Second - 10*time.Second
	select {
	case <-a.Ctx.Done():
		return false
	case <-time.After(wifiSettle):
	}
	for {
		if res, err := a.run(*pc, remoteWifiConfirm, nil, ""); err == nil && res.Status == 0 {
			w, _ := wifiWord(string(res.Stdout))
			return w == "confirmed"
		}
		(*pc).Close()
		if time.Since(t0) > limit {
			return false
		}
		select {
		case <-a.Ctx.Done():
			return false
		case <-time.After(wifiRetry):
		}
		nc, err := a.dial(ip)
		if err != nil {
			continue
		}
		*pc = nc
		if a.wifiPut(nc) != nil { // the RAM copy is there unless the camera restarted
			continue
		}
	}
}

func (a *App) wifiRefused(word string, status int) error {
	switch word {
	case "BAD_SSID":
		return a.UI.Fail("the camera refused the network name.", "use 1 to 32 characters; nothing was changed.")
	case "BAD_PASSWORD":
		return a.UI.Fail("the camera refused the password.", fmt.Sprintf("WPA wants %d to %d printable ASCII characters (or exactly 64 hexadecimal digits); nothing was changed.", wifiPassMin, wifiPassMax))
	case "NO_CONF":
		return a.UI.Fail("the camera has no saved Wi-Fi network to change.", "a wired camera, or one that was never set up for Wi-Fi: see docs/troubleshooting.md.")
	case "BUSY":
		return a.UI.Fail("another Wi-Fi change is waiting for its confirmation on the camera.", "wait a minute (it undoes itself) and try again.")
	case "REVERTED":
		return a.UI.Fail("the camera's Wi-Fi program stopped after the change, so the old file was put back at once.", "nothing is changed; check the name and password.")
	case "WRITE_FAILED":
		return a.UI.Fail("the camera could not write its Wi-Fi file safely.", "nothing was changed.")
	case "UNKNOWN_SSID":
		return a.UI.Fail("that network is not saved on the camera.", fmt.Sprintf("see the list: %s wifi list", Prog))
	case "REFUSED_LAST":
		return a.UI.Fail("that is the only network saved on the camera: removing it would leave the camera without Wi-Fi.", fmt.Sprintf("add the new network first: %s wifi add", Prog))
	case "REFUSED_CURRENT":
		return a.UI.Fail("that is the network the camera uses now.",
			fmt.Sprintf("add the new network first (%s wifi add); to remove this one anyway while another is saved, add --force.", Prog))
	case "REFUSED_UNKNOWN":
		return a.UI.Fail("the camera cannot tell which network it uses (it has no iwconfig or iw), so it cannot be sure this is not the one in use.",
			fmt.Sprintf("if this computer reaches the camera over a network that stays saved, --force is safe: the change is undone by the camera itself if it stops answering (%s wifi remove NAME --force).", Prog))
	}
	return a.UI.Fail(fmt.Sprintf("the camera's Wi-Fi helper failed (status %d).", status), "read the lines above; nothing was confirmed.")
}

func (a *App) wifiRemoveCmd(args []string) error {
	ssid := a.Opt.SSID
	if len(args) > 1 || (len(args) == 1 && ssid != "") {
		return usageErr(fmt.Sprintf("akam: wifi remove takes one network name (see %s help)", Prog))
	}
	if len(args) == 1 {
		ssid = args[0]
	}
	if ssid == "" {
		return usageErr(fmt.Sprintf("akam: wifi remove needs the network name: %s wifi remove NAME (see %s wifi list)", Prog, Prog))
	}
	if !wifiSSIDValid(ssid) {
		return a.UI.Fail("invalid network name.", "nothing was changed.")
	}
	a.banner("Remove a Wi-Fi network from the camera")
	if a.UI.Dry() {
		cmd := remoteWifiRemove
		if a.Opt.Force {
			cmd = remoteWifiRemoveForce
		}
		a.UI.Say("  WOULD ask: Remove the network from the camera? [y/N] (default: No)")
		a.UI.Say("  WOULD send over SSH on the camera: " + cmd + " (the camera refuses the network in use unless --force, and the last network always)")
		return nil
	}
	c, ip, err := a.wifiConnect()
	if err != nil {
		return err
	}
	defer func() { c.Close() }()
	l, err := a.wifiReadList(c)
	if err != nil {
		return err
	}
	found := false
	for _, n := range l.Nets {
		found = found || n.SSID == ssid
	}
	if !found {
		return a.wifiRefused("UNKNOWN_SSID", 3)
	}
	if !a.confirm2K(fmt.Sprintf("Remove the network %s from the camera?", ui.Sanitize(ssid))) {
		a.UI.Say("  Left as it was.")
		return nil
	}
	cmd := remoteWifiRemove
	if a.Opt.Force {
		cmd = remoteWifiRemoveForce
	}
	res, err := a.run(c, cmd, bytes.NewReader(wifiStdin(ssid)), "'"+cmd+"' < SSID (not logged)")
	if err != nil {
		return a.UI.Fail(err.Error(), "")
	}
	word, dead := wifiWord(string(res.Stdout))
	if word != "removed" {
		return a.wifiRefused(word, res.Status)
	}
	if !a.wifiConfirm(&c, ip, dead) {
		return a.UI.Fail("the camera did not come back, or went back to its previous Wi-Fi settings.", "the change is undone by the camera itself; check with: "+Prog+" wifi list")
	}
	a.UI.Good(fmt.Sprintf("  %s was removed and the camera answers.", ui.Sanitize(ssid)))
	return nil
}

// wifiScreen is the Wi-Fi entry of the Network screen: add a network (the camera keeps its current one), list, remove.
func (a *App) wifiScreen() error {
	items := []string{"Add a network (the camera keeps its current one and moves by itself)", "List the saved networks", "Remove a saved network", "Back"}
	i, err := a.UI.Pick("Wi-Fi networks:", items)
	if err != nil {
		return nil
	}
	switch i {
	case 0:
		return a.wifiAddCmd(nil)
	case 1:
		return a.wifiListCmd(nil)
	case 2:
		if err := a.wifiListCmd(nil); err != nil {
			return err
		}
		name, perr := a.UI.Prompt("  Network to remove (empty cancels):", "")
		if perr != nil || strings.TrimSpace(name) == "" {
			return nil
		}
		return a.wifiRemoveCmd([]string{strings.TrimSpace(name)})
	}
	return nil
}
