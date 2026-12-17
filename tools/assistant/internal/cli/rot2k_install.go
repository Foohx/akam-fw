package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
	"github.com/Foohx/akam-fw/tools/assistant/internal/kit"
	"github.com/Foohx/akam-fw/tools/assistant/internal/models"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testhook"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// The install and update flows of the card-less 2K (kind cardless-appfs), on Linux, macOS and Windows, in Go only:
//
//	prepare-2k-sd   the first-install SD card from the kit (no flash is written)
//	update          one flow: detect (signed API), kit, image, what changes, rehearsal, confirmation, write, wait,
//	                verify, previous image kept; --rollback flashes the previous image with the same gates
//
// The write itself is appfs.Flash (the port of tools/flash_appfs.sh): this file only orders the screens and asks
// the questions. Nothing here writes flash without the recovery acknowledgement and the typed confirmation (a --yes
// flag answers the typed question and the rehearsal question only, and --recovery-at-hand is a second, separate
// flag for the recovery question; both need a terminal).

// is2K reports whether the current camera (or --model) is served by the appfs installer.
func (a *App) is2K() bool {
	id := strings.TrimSpace(a.Opt.Model)
	if id == "" {
		id = a.cameraType()
	}
	m, ok := models.ByID(id)
	if !ok {
		return false
	}
	f, err := installer.For(m)
	return err == nil && f == installer.Appfs
}

// modelID2K is the registry id of the camera being served.
func (a *App) modelID2K() string {
	if id := strings.TrimSpace(a.Opt.Model); id != "" {
		return id
	}
	return a.cameraType()
}

// kit2K returns the verified 2K kit: --kit FILE (tarball, checked against its SHA256SUMS) or DIR (needs --allow-dir: a folder is
// not checked against any SHA256SUMS), else the newest firmware release that has a kit for the model, downloaded over HTTPS and verified.
func (a *App) kit2K() (*appfs.Kit, error) {
	model := a.modelID2K()
	path := a.Opt.Kit
	if path == "" {
		var err error
		if path, err = a.download2KKit(model); err != nil {
			return nil, err
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, a.UI.Fail("kit not found: "+path, "check the path given to --kit.")
	}
	if st.IsDir() {
		if !a.Opt.AllowDir {
			return nil, a.UI.Fail("the kit is a folder, which is not checked against any SHA256SUMS.",
				"pass the .tar.xz of the release, or --allow-dir if you built this folder yourself.")
		}
		// a local folder the operator trusts (--allow-dir): the only place a development (test grade) kit is accepted
		k, err := appfs.LoadKit(path, appfs.AllowTestGrade())
		if err != nil {
			return nil, a.UI.Fail("the kit is not usable: "+ui.Sanitize(err.Error()), "get the kit of the 2K from the release.")
		}
		if k.IsTestGrade() {
			a.UI.Warn("this kit is a DEVELOPMENT kit (kit_grade=" + ui.Sanitize(k.Manifest["kit_grade"]) + "), not a release, and a folder is not checked against any SHA256SUMS: you are trusting it entirely.")
		}
		return k, a.kitModelCheck(k, model)
	}
	tmp, err := os.MkdirTemp(a.St.Dir, "kit2k-")
	if err != nil {
		return nil, a.UI.Fail("cannot create a work folder: "+err.Error(), "")
	}
	defer os.RemoveAll(tmp)
	ext := filepath.Join(tmp, "kit")
	opts := kit.Options{
		Expect:    a.Opt.ExpectSHA256,
		ExtractTo: ext, Layout: appfs.KitLayout(), ExpectModel: model,
		Say:  func(s string) { a.UI.Say("  " + s) },
		Warn: func(s string) { fmt.Fprintln(a.Streams.Err, "WARNING: "+s) },
	}
	if _, err := a.verifyKitFile(opts, path); err != nil {
		return nil, err
	}
	k, err := appfs.LoadKit(ext)
	if err != nil {
		return nil, a.UI.Fail("the kit is not usable: "+ui.Sanitize(err.Error()), "get the kit of the 2K from the release.")
	}
	return k, a.kitModelCheck(k, model)
}

func (a *App) kitModelCheck(k *appfs.Kit, model string) error {
	if got := k.Manifest["model"]; got != model {
		return a.UI.Fail(fmt.Sprintf("this kit is for %s, not %s.", models.Label(got), models.Label(model)), "use the kit of this camera's model.")
	}
	a.UI.Good(fmt.Sprintf("  Kit verified (version %s, source %s).", k.Version(), shortCommit(k.Commit())))
	return nil
}

func shortCommit(c string) string {
	if len(c) > 12 {
		return c[:12]
	}
	return c
}

// download2KKit downloads the tarball, SHA256SUMS of the wanted (or newest) release into the downloads
// folder and returns the tarball path. Nothing is run; verification is the caller's.
func (a *App) download2KKit(model string) (string, error) {
	ver := strings.TrimPrefix(a.Opt.Version, "v")
	if ver == "" {
		rels, err := a.releaseList()
		if err != nil || len(rels) == 0 {
			return "", a.UI.Fail("cannot tell which firmware release to download for "+models.Label(model)+".",
				fmt.Sprintf("pass --version X.Y.Z (see https://github.com/%s/releases) or --kit FILE.", a.repo()))
		}
		ver = rels[0].Version
		a.UI.Say("  Newest firmware release for " + models.Label(model) + ": " + ver + ".")
	}
	if !validKitVersion(ver) {
		return "", a.UI.Fail(fmt.Sprintf("'%s' is not a valid version.", ver), "use a number such as 0.1.0.")
	}
	if err := kit.CheckFirmwareVersion(ver); err != nil {
		return "", a.UI.Fail(err.Error()+".", "see https://github.com/"+a.repo()+"/releases for the releases this assistant can use.")
	}
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s", a.repo(), kit.ReleaseTag(ver))
	a.UI.Say("  Release source: " + a.repoText() + ".")
	if o := testhook.Env("AKAM_KIT_URL_BASE"); o != "" { // test hook; still HTTPS only
		base = strings.TrimRight(o, "/") + "/" + kit.ReleaseTag(ver)
	}
	dir := filepath.Join(a.Cams.Base, "downloads", ver+"-"+model)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", a.UI.Fail("cannot create "+dir+": "+err.Error(), "")
	}
	file := kit.KitFile(model, ver)
	// The kit is only used when its line in SHA256SUMS of the same release matches (kit.VerifyTarball).
	for _, f := range []struct {
		name string
		max  int64
	}{{file, int64(kit.MaxKitDownload)}, {"SHA256SUMS", kit.MaxSmallDownload}} {
		_ = os.Remove(filepath.Join(dir, f.name))
		if err := a.download(base+"/"+f.name, filepath.Join(dir, f.name), f.max); err != nil {
			var he *kit.HTTPError
			if errors.As(err, &he) && (he.Code == 404 || he.Code == 410) {
				return "", a.UI.Fail(fmt.Sprintf("firmware release %s was not found, or it has no kit for %s (%s).", ver, models.Label(model), f.name),
					fmt.Sprintf("see https://github.com/%s/releases, or use a kit you already have: --kit FILE.", a.repo()))
			}
			return "", a.UI.Fail(fmt.Sprintf("download of %s failed (%v).", f.name, err), "check your network and retry, or use --kit FILE.")
		}
	}
	return filepath.Join(dir, file), nil
}

// ---------------------------------------------------------------- prepare-2k-sd

func (a *App) cmdPrepare2KSD() error {
	if err := a.appfsGate("prepare-2k-sd"); err != nil {
		return err
	}
	a.UI.Banner("Prepare the first-install SD card of the 2K")
	a.UI.Say("  This card boots the camera into Akam with no flash write: remove it and the camera is back to what is in its flash.")
	a.UI.Say("  It holds your Wi-Fi key (as a 256-bit PSK, not the password) and your SSH public key. Treat it as private.")
	if a.Opt.RescueTelnet {
		a.UI.Warn("--rescue-telnet: while this card is in the camera, a root shell is open on telnet port 23 with NO password. Anyone on your network can use it. Use this card for rescue only and remove it afterwards.")
	} else {
		a.UI.Say("  The card disables the rescue telnet (flag akam/no_telnet): the camera is reached over SSH with your key. For a rescue card that keeps telnet, use --rescue-telnet.")
	}
	if a.UI.Dry() {
		a.UI.Say("  WOULD verify the 2K kit, ask for the SSH key and the Wi-Fi, offer the optional services (microphone, stream password, ONVIF, MQTT, time sync: all off by default, passwords not shown), ask the red-box yes/no, then write an MBR + FAT32 card and verify every file by sha256.")
		return nil
	}
	if err := a.UI.RequireTTY("preparing the card"); err != nil {
		return ui.ErrFailed
	}
	if a.Opt.RescueTelnet {
		ok, derr := a.UI.Danger("Rescue card: passwordless root telnet", "Make a card that keeps the passwordless root telnet?",
			"While this card is in the camera, port 23 gives a root shell with NO password to anyone on your network.",
			"Use it for a rescue only and remove it afterwards. A normal first-install card does not need it.")
		if derr != nil || !ok {
			return a.UI.Fail("not confirmed.", "nothing was written. Without --rescue-telnet the card disables telnet.")
		}
	}
	k, err := a.kit2K()
	if err != nil {
		return err
	}
	if !k.HasCard() {
		return a.UI.Fail("this kit has no SD card files.", "get the current release (a kit built before the card installer).")
	}
	pub, err := a.sshChoosePubkey()
	if err != nil {
		return err
	}
	if err := pubkeyCheck(a, pub); err != nil {
		return err
	}
	pk, err := os.ReadFile(pub)
	if err != nil {
		return a.UI.Fail("cannot read the public key: "+err.Error(), "")
	}
	c, info, err := a.sdChooseDevice()
	if err != nil {
		return err
	}
	ssid, pass, err := a.sdGetWifi()
	if err != nil {
		return err
	}
	decloud := false
	if ok, e := a.UI.AskYN("Block the vendor cloud at boot (flag akam/decloud)?"); e == nil {
		decloud = ok
	}
	setup, err := a.askSetup2K()
	if err != nil {
		return err
	}
	card, err := appfs.BuildCard(k, appfs.CardInput{PubKey: pk, SSID: ssid, Pass: pass, Decloud: decloud, RescueTelnet: a.Opt.RescueTelnet, Setup: setup})
	if err != nil {
		return a.UI.Fail("preparing the card failed: "+err.Error(), "the camera was not touched; fix the problem above and retry.")
	}
	if err := a.sdConfirmErase(c, info, "erase"); err != nil {
		return err
	}
	lines, err := a.sd().Prepare(c, card.Files, card.Verify)
	a.showVerify(lines)
	if err != nil {
		a.UI.Err(err.Error())
		return a.UI.Fail("preparing the card failed.", "the camera was not touched; fix the problem above and retry.")
	}
	a.UI.Good(fmt.Sprintf("  Card ready (%d files, every one checked by sha256 after the write).", len(card.Files)))
	if setup != nil {
		a.keepChosen(setup.AuthUser, setup.AuthPass, setup.MQTTHost, setup.MQTTUser, setup.MQTTPass)
	}
	a.UI.Say("  Next: power the camera off, insert the card, power it on, wait about 3 minutes, then run: " + Prog + " find-camera")
	return nil
}

// ---------------------------------------------------------------- update

func (a *App) imageStore() appfs.ImageStore {
	return appfs.ImageStore{Dir: filepath.Join(a.St.Dir, "appfs-images")}
}

// apiKey2K is the camera's API key: --api-key-file, the camera's state folder (api_key, 0600) or AKAM_KEY_ID and
// AKAM_KEY_SECRET. ok is false when none is available.
func (a *App) apiKey2K() (akamapi.Key, bool, error) {
	paths := []string{a.Opt.APIKeyFile, filepath.Join(a.St.Dir, "api_key")}
	for i, p := range paths {
		if p == "" {
			continue
		}
		k, err := akamapi.LoadKey(p)
		if err == nil {
			// a key read from a file is redacted from every screen and log, like one given by the environment
			a.Secrets.Add(hex.EncodeToString(k.Secret))
			if note := keyFileNote(runtime.GOOS); note != "" && !a.keyNoted {
				a.keyNoted = true
				a.UI.Say("  " + note)
			}
			return k, true, nil
		}
		if i == 0 || !errors.Is(err, os.ErrNotExist) { // a named file must work; a stale default is reported
			return akamapi.Key{}, false, err
		}
	}
	if id, sec := os.Getenv("AKAM_KEY_ID"), a.envSecret("AKAM_KEY_SECRET"); id != "" && sec != "" {
		a.Secrets.Add(sec)
		k, err := akamapi.ParseKey(id + ":" + sec)
		return k, err == nil, err
	}
	return akamapi.Key{}, false, nil
}

// keyFileNote is said when a key file is read on a system where the program cannot check who may read the file.
func keyFileNote(goos string) string {
	if goos != "windows" {
		return ""
	}
	return "Windows: the permissions of the API key file are not checked by this program. Keep it in your own user profile folder, not in a shared one."
}

// detect2K asks the signed API for the model and version. A missing key or a closed API is not an error: the
// update still runs, its flash gates prove the image on the camera byte for byte.
// reason is empty when the camera answered, else why it was not asked ("no API key", ...).
func (a *App) detect2K(ip string) (appfs.Camera, string) {
	k, ok, err := a.apiKey2K()
	if err != nil {
		a.UI.Warn("the API key cannot be used: " + ui.Sanitize(err.Error()))
		return appfs.Camera{}, "the API key cannot be used"
	}
	if !ok {
		a.UI.Say("  No API key for this camera: its model and version are not read (the write is still checked byte for byte against the recorded image).")
		a.UI.Say("  " + importKeyHint())
		return appfs.Camera{}, "no API key"
	}
	cam, err := a.camAPI(ip, k).Info(a.Ctx)
	if err != nil {
		switch {
		case errors.Is(err, akamapi.ErrAuth):
			a.UI.Warn("the camera refused the API key (revoked or wrong camera): model and version not read.")
			return appfs.Camera{}, "the camera refused the API key"
		default:
			a.UI.Say("  The camera did not answer the control API (" + ui.Sanitize(err.Error()) + "): model and version not read.")
			return appfs.Camera{}, "the control API did not answer"
		}
	}
	if cam.Version() == "" {
		a.UI.Say(fmt.Sprintf("  The camera says: model %s; it does not report its Akam version (no version file in its image), so the downgrade check uses only the version recorded at the last update here.", ui.Sanitize(cam.Model)))
	} else {
		a.UI.Say(fmt.Sprintf("  The camera says: model %s, Akam %s.", ui.Sanitize(cam.Model), ui.Sanitize(cam.App)))
	}
	return appfs.Camera{Model: cam.Model, Version: cam.Version()}, ""
}

// askWithoutAPI lists what is not checked when the camera cannot be asked its model and version, and asks whether
// to go on (default No; --yes goes on, it is explicit).
func (a *App) askWithoutAPI(reason string) error {
	a.UI.Warn("Without the camera's API (" + reason + ") these checks are skipped:")
	for _, l := range []string{
		"the model the camera reports is not compared with this update (the kit and your backup are still checked for the model);",
		"the version running now is not read from the camera: the downgrade check uses only the version recorded at the last update here (none recorded: no downgrade check);",
		"the version after the reboot is not read from the camera. The image itself is still compared byte for byte, before and after the reboot.",
	} {
		a.UI.Say("  - " + l)
	}
	if a.Opt.Yes {
		return nil
	}
	ok, err := a.UI.AskYN("Continue without them?")
	if err != nil || !ok {
		return a.UI.Fail("not continued.", "nothing was changed. Give the camera's API key (--api-key-file FILE) to run these checks.")
	}
	return nil
}

// dryKit2K says what the kit check of a dry run is: a kit file is really verified (SHA256SUMS, manifest, layout,
// model; read only, nothing is extracted into the state), anything else is worded as not done.
func (a *App) dryKit2K() error {
	path := a.Opt.Kit
	if path == "" {
		a.UI.Say("  WOULD download the newest kit (or --version) over HTTPS and verify it (not done in a dry run).")
		return nil
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		a.UI.Say("  WOULD read the kit " + ui.Sanitize(path) + " and verify it (not done in a dry run: it is not a kit file we can open here).")
		return nil
	}
	res, err := kit.VerifyTarball(path, kit.Options{Expect: a.Opt.ExpectSHA256, Layout: appfs.KitLayout(), ExpectModel: a.modelID2K()})
	if err != nil {
		fmt.Fprintln(a.Streams.Err, err.Error())
		return a.UI.Fail("the kit failed verification (see the message above).", "do not use it. Download it again or get it from the official release page.")
	}
	defer res.Close()
	a.UI.Good("  Kit verified, read only (SHA256SUMS, manifest, layout, model): version " + ui.Sanitize(res.Manifest["akam_version"]) + ".")
	return nil
}

func (a *App) camAPI(ip string, k akamapi.Key) *akamapi.Client {
	if a.Hooks.CamAPI != nil {
		return a.Hooks.CamAPI(ip, k)
	}
	return akamapi.New(ip, k)
}

// backupDir2K is the verified full backup: --backup-dir, the recorded one, or asked.
func (a *App) backupDir2K() (string, error) {
	d := a.Opt.BackupDir
	if d == "" {
		d = a.St.Get("rot2k_backup")
	}
	if d == "" && a.UI.Interactive() {
		var err error
		if d, err = a.UI.Prompt("  Folder of your full backup of the 2K (mtd0..mtd5.bin and SHA256SUMS):", ""); err != nil {
			return "", ui.ErrFailed
		}
	}
	if d == "" {
		return "", a.UI.Fail("no backup folder.", "the update is built from YOUR backup of the camera (mtd3.bin) and compared with it: pass --backup-dir DIR.")
	}
	if _, err := os.Stat(filepath.Join(d, "mtd3.bin")); err != nil {
		return "", a.UI.Fail("no mtd3.bin in "+d+".", "pass the folder of the full backup (mtd0..mtd5.bin and SHA256SUMS).")
	}
	return d, nil
}

func (a *App) cmdUpdate2K() error {
	if err := a.appfsGate("update"); err != nil {
		return err
	}
	if a.Opt.Stock {
		return a.UI.Fail("--stock is the 1080p way back to the stock firmware.", "on the 2K use --rollback (previous image) or the SD card recovery; see docs/porting/lsc-rotatable-2k/cardless-appfs.md.")
	}
	title := "Update the card-less 2K"
	if a.Opt.Rollback {
		title = "Roll the card-less 2K back to its previous image"
	}
	a.UI.Banner(title)
	if a.UI.Dry() {
		for _, l := range []string{
			"1. check: open one SSH connection (host key and key passphrase first), read the model and the Akam version over the signed API (read only), verify the kit and build the image from your backup, or take the previous image, show what changes; a camera installed before 0.1.0 (no record of its image) is detected, mtd3 is read back twice and adopted after your yes",
			"2. rehearsal on the camera: stops the app, moves the helpers to RAM, restores everything within 120 s, writes no flash (asks first)",
			"3. the explicit confirmation of the write: recovery means at hand (asked once), then the image hash and the partition typed by you; the write is read back and compared before any reboot, and the camera is never rebooted by this program",
			"4. you power-cycle the camera",
			"5. the program waits, compares mtd3 and the version, then records the previous image for a rollback",
		} {
			a.UI.Say("  WOULD " + l)
		}
		if !a.Opt.Rollback {
			return a.dryKit2K()
		}
		return nil
	}
	if err := a.UI.RequireTTY("updating the camera"); err != nil {
		return ui.ErrFailed
	}
	ip, err := a.camNeedIP()
	if err != nil {
		return err
	}
	a.UI.Bold(fmt.Sprintf("Step 1 of %d: checking the camera, the kit and the image (nothing is changed on the camera).", appfs.TotalSteps))
	// the host key question and the key passphrase come first, before anything is done on the camera: one
	// connection, then every later one (the rehearsal's hot port included, same pin) goes through without a question
	conn, err := a.flashDial(ip)(0)
	if err != nil {
		return a.UI.Fail("cannot connect to the camera: "+ui.Sanitize(err.Error())+".", "nothing was changed.")
	}
	pctx, cancel := context.WithTimeout(a.Ctx, 30*time.Second) // a stalled camera must not hang the assistant
	_, rerr := conn.Run(pctx, "true", nil)
	cancel()
	conn.Close()
	if rerr != nil {
		return a.UI.Fail("the camera did not run a first command: "+ui.Sanitize(rerr.Error())+".", "nothing was changed.")
	}
	bdir, err := a.backupDir2K()
	if err != nil {
		return err
	}
	in := appfs.UpdateInput{ModelID: a.modelID2K(), BackupDir: bdir, Store: a.imageStore(), Hot: !a.Opt.Card, Force: a.Opt.Force,
		Rollback: a.Opt.Rollback, Target: "root@" + ip, Say: func(s string) { a.UI.Say("  " + s) }}
	in.WorkDir = filepath.Join(a.St.Dir, "appfs-flash-"+time.Now().UTC().Format("20060102T150405Z"))
	var noAPI string
	in.Camera, noAPI = a.detect2K(ip)
	if noAPI != "" {
		if err := a.askWithoutAPI(noAPI); err != nil {
			return err
		}
		in.NoAPIReason = noAPI
	}
	if a.Opt.CurrentImage != "" {
		if in.CurrentOverride, err = os.ReadFile(a.Opt.CurrentImage); err != nil {
			return a.UI.Fail("cannot read --current-image: "+err.Error(), "")
		}
	}
	if !in.Rollback {
		if in.Kit, err = a.kit2K(); err != nil {
			return err
		}
	}
	// an earlier write that was never recorded is settled first, from a read-only dump of mtd3
	also := ""
	if in.CurrentOverride != nil {
		also = fmt.Sprintf("%x", sha256.Sum256(in.CurrentOverride))
	}
	if _, err := in.Store.Reconcile(a.Ctx, a.flashDial(ip), also, func(s string) { a.UI.Say("  " + s) }); err != nil {
		return a.UI.Fail(ui.Sanitize(err.Error()), "")
	}
	if in.CurrentOverride != nil {
		if appfs.IsLegacyImage(in.CurrentOverride) {
			a.sayPre010(in.Camera.Version)
		}
	} else if !in.Rollback {
		if err := a.adoptCurrent2K(ip, bdir, in.Camera.Version, in.Store); err != nil {
			return err
		}
	}
	p, err := appfs.PrepareUpdate(in)
	switch {
	case errors.Is(err, appfs.ErrUpToDate):
		a.UI.Good("  The camera already runs this image: nothing to update.")
		return nil
	case err != nil:
		return a.UI.Fail(ui.Sanitize(err.Error())+".", "nothing was sent to the camera.")
	}
	a.UI.Blank()
	a.UI.Bold("What will change")
	for _, l := range p.Summary() {
		a.UI.Say("  " + l)
	}
	a.UI.Blank()
	_ = a.St.Set("rot2k_backup", bdir)
	res, err := appfs.RunUpdate(p, a.runDeps2K(ip))
	switch {
	case errors.Is(err, appfs.ErrNoRecovery):
		a.UI.Say("  " + err.Error())
		return ui.ErrFailed
	case errors.Is(err, appfs.ErrNotConfirmed):
		a.UI.Say("  Not confirmed: nothing was written.")
		return ui.ErrFailed
	}
	if err != nil {
		return a.UI.Fail(ui.Sanitize(strings.TrimPrefix(err.Error(), "flash_appfs: ERROR: "))+".",
			"see the lines above. Never retry a failed write by hand without reading the recovery instructions in them; the Akam SD card inserted at power-up overrides the flashed image.")
	}
	_ = a.St.SetMany([][2]string{{"rot2k_image_sha", p.SHA}, {"rot2k_version", p.ToVersion}})
	a.UI.Good(fmt.Sprintf("  Updated and verified: mtd3 is the new image (sha256 %s...).", p.SHA[:16]))
	if res.Note != "" {
		a.UI.Warn(res.Note)
	}
	a.UI.Say("  The previous image is kept: " + Prog + " update --rollback puts it back with the same checks.")
	return nil
}

// sayPre010 says what an installation older than 0.1.0 implies for this update.
func (a *App) sayPre010(camVersion string) {
	a.UI.Warn("Installation older than 0.1.0 detected: this camera runs an image made by the first scripts (its program is still named akam2k_rtsp or ak_rtsp).")
	if camVersion == "" {
		a.UI.Say("  It reports no Akam version, and this assistant has no record of its image.")
	}
	a.UI.Say("  The update is the same as for any camera: the image on the camera must equal the one this assistant knows, byte for byte, before anything is written.")
}

// knownImageDirs are the folders the first scripts left images in, searched for a file equal to the image read back.
func (a *App) knownImageDirs() []string {
	dirs := []string{a.Opt.ImageDir, "dist/rot2k-appfs"}
	if a.Hooks.SourceRoot != "" {
		dirs = append(dirs, filepath.Join(a.Hooks.SourceRoot, "dist", "rot2k-appfs"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(h, "akam-rot2k-flashed-images"))
	}
	return append(dirs, filepath.Join(a.St.Dir, "appfs-flash-images"))
}

// adoptCurrent2K is the case of a camera installed before 0.1.0: the store has no current image. It reads mtd3 back
// (read only, twice), checks it is an Akam image and not the stock appfs, asks (default No; --yes goes on) and records
// it as the current image. Nothing is written on the camera; the update's own gates still run on it afterwards.
func (a *App) adoptCurrent2K(ip, bdir, camVersion string, st appfs.ImageStore) error {
	if _, _, err := st.Load("current"); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil // recorded already (or a damaged record, which PrepareUpdate reports)
	}
	a.UI.Blank()
	a.UI.Warn("This assistant has no record of the image on the camera: it was installed by the scripts, by hand, or before 0.1.0.")
	a.UI.Say("  It can read the image back from the camera (read only, twice) and use it as the reference of this update.")
	stock, _ := os.ReadFile(filepath.Join(bdir, "mtd3.bin"))
	ad, err := appfs.Adopt(a.Ctx, a.flashDial(ip), stock, func(s string) { a.UI.Say("  " + s) })
	if err != nil {
		hint := "nothing was changed. Give the image yourself with --current-image FILE if you have it."
		if errors.Is(err, appfs.ErrStockAppfs) {
			hint = "nothing was changed."
		}
		return a.UI.Fail(ui.Sanitize(err.Error())+".", hint)
	}
	if ad.Legacy {
		a.sayPre010(camVersion)
	}
	a.UI.Say(fmt.Sprintf("  mtd3: two identical reads, an Akam image (%s), sha256 %s.", ad.Files, ad.SHA))
	if f := appfs.FindKnownImage(ad.SHA, a.knownImageDirs()); f != "" {
		a.UI.Say("  The same file is on this PC: " + ui.Sanitize(f))
	}
	if !a.Opt.Yes {
		ok, err := a.UI.AskYN("Use this image as the one on the camera (it is only recorded on this PC)?")
		if err != nil || !ok {
			return a.UI.Fail("not adopted.", "nothing was changed. Give the image with --current-image FILE instead.")
		}
	}
	sign, _ := appfs.Sign(ad.Image)
	meta := appfs.ImageMeta{SHA256: ad.SHA, Sign: sign, Version: camVersion, Time: time.Now().UTC().Format(time.RFC3339)}
	if err := st.SetCurrent(ad.Image, meta); err != nil {
		return a.UI.Fail("the image could not be recorded: "+ui.Sanitize(err.Error())+".", "nothing was changed on the camera.")
	}
	a.UI.Good("  Recorded as the image on the camera: the update (and a later rollback) starts from it.")
	return nil
}

// flashDial opens the camera's ssh (port 0) or the temporary hot one.
func (a *App) flashDial(ip string) func(int) (appfs.Conn, error) {
	return func(port int) (appfs.Conn, error) {
		c, e := a.dialPort(ip, portOr(port, a.Env.PortSSH))
		if e != nil {
			return nil, e
		}
		return c, nil
	}
}

// runDeps2K wires RunUpdate to the camera, the terminal and the API.
func (a *App) runDeps2K(ip string) appfs.RunDeps {
	deps := appfs.Deps{Out: func(l string) { a.UI.Say("  " + l) }, Ctx: a.Ctx, Dial: a.flashDial(ip)}
	yes := a.Opt.Yes
	rd := appfs.RunDeps{
		FlashDeps: deps,
		Say:       func(s string) { a.UI.Bold(s) },
		Asks: appfs.Asks{
			AckRecovery: func() (bool, error) {
				if yes && a.Opt.RecoveryAtHand {
					a.UI.Say("  --recovery-at-hand: you accepted the risk of the write (a power cut during it can need a UART or a CH341A programmer).")
					return true, nil
				}
				return a.UI.Danger("Card-less appfs flash: NO SAFETY NET DURING THE WRITE", "Write over SSH anyway, accepting this risk?",
					"Camera: root@"+ip, "The write takes 1-2 minutes. Keep the camera and the network powered and do not touch them.",
					"The Akam SD card brings back an appfs that MOUNTS. A power cut or crash DURING the write leaves mtd3 half written:",
					"then only a UART (U-Boot sf write) or a CH341A programmer brings it back.")
			},
			ConfirmRehearsal: func() (bool, error) {
				if yes {
					return true, nil
				}
				return a.UI.AskYN("Run the rehearsal now (it stops the app for about a minute, the camera restores it by itself within 120 s; no flash is written)?")
			},
			ConfirmWrite: func(sha string) (bool, error) {
				if yes {
					return true, nil
				}
				a.UI.Warn("This WRITES the camera flash (mtd3).")
				want := fmt.Sprintf("%s mtd3", sha[:12])
				ans, e := a.UI.Prompt(fmt.Sprintf("Type exactly '%s' (first 12 digits of the image sha256, then the partition) to write it", want), "")
				return e == nil && strings.TrimSpace(ans) == want, e
			},
		},
		// No PowerCycle: the update waits by itself for the camera to go down and come back (also with --yes or without a
		// terminal). In an interactive run Enter says "it is already back" and ends the wait.
		// No "press Enter to skip": a prompt left reading the keyboard after the wait ends by itself would take the
		// next key of the session (TUI, a later question). The wait sees the camera go down and come back on its own.
		SkipWait: nil,
		Detect: func(ctx context.Context) (appfs.Camera, error) {
			k, ok, err := a.apiKey2K()
			if err != nil || !ok {
				return appfs.Camera{}, errors.New("no API key")
			}
			in, err := a.camAPI(ip, k).Info(ctx)
			return appfs.Camera{Model: in.Model, Version: in.App}, err // raw: after the reboot "unknown" is a mismatch to report, not a version to wait for
		},
	}
	return rd
}

// ---------------------------------------------------------------- seed-2k

// cmdSeed2K copies the card's Wi-Fi settings and SSH key into /config/akam of the camera, over SSH, while it runs
// from the first-install card and before the appfs flash. The copy is made by the camera: nothing secret is read,
// shown or stored on this PC.
func (a *App) cmdSeed2K() error {
	if err := a.appfsGate("seed-2k"); err != nil {
		return err
	}
	a.UI.Banner("Seed the Wi-Fi and the SSH key of the card-less 2K (once, before the appfs flash)")
	a.UI.Say("  The card-less camera reads its Wi-Fi settings and its SSH key from /config/akam (jffs2, kept across the flash).")
	a.UI.Say("  Without them it would have no Wi-Fi and no SSH. This copies them from the first-install card it runs from now.")
	if a.UI.Dry() {
		a.UI.Say("  WOULD connect over SSH, check that the camera runs from the card, then copy akam/wpa.conf and akam/authorized_keys")
		a.UI.Say("  of the card to /config/akam on the camera (mode 0600, checked by md5, a file already there is never overwritten).")
		a.UI.Say("  Nothing secret is shown or stored on this PC. Small writes to the config partition, not to the firmware.")
		return nil
	}
	if err := a.UI.RequireTTY("seeding /config/akam"); err != nil {
		return ui.ErrFailed
	}
	ip, err := a.camNeedIP()
	if err != nil {
		return err
	}
	ok, err := a.UI.AskYN("Copy the Wi-Fi settings and the SSH key of the card into /config/akam on the camera at " + ip + "?")
	if err != nil || !ok {
		return a.UI.Fail("not confirmed.", "nothing was changed.")
	}
	conn, err := a.flashDial(ip)(0)
	if err != nil {
		return a.UI.Fail("cannot connect to the camera: "+ui.Sanitize(err.Error())+".", "nothing was changed.")
	}
	defer conn.Close()
	if _, err := appfs.Seed(a.Ctx, conn, func(s string) { a.UI.Say("  " + ui.Sanitize(s)) }); err != nil {
		return a.UI.Fail(ui.Sanitize(err.Error())+".", "nothing was flashed. Fix the problem above and run "+Prog+" seed-2k again.")
	}
	a.UI.Good("  /config/akam is ready (nothing secret was shown). Next: " + Prog + " appfs-build, then appfs-flash.")
	return nil
}
