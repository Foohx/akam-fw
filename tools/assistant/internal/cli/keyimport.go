package cli

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
)

// api-key import FILE (and key-2k import FILE): keep an API key that already exists, made by the scripts before 0.1.0
// or by hand on the camera, so this assistant can use it. The key is checked first against the camera with ONE signed,
// read-only call (GET /info); a key the camera refuses is never kept. It is stored like a key this assistant made
// (api_key in the camera's state folder, 0600), and neither the file's content nor the secret is printed or logged.

// maxKeyImportSize is the largest key file read: a key is 73 bytes, a few more for line ends.
const maxKeyImportSize = 4096

// importKeyHint is the line of every "No API key" message that tells how to bring a key made earlier.
func importKeyHint() string {
	return "a key made by the scripts before 0.1.0 can be imported: " + Prog + " api-key import FILE (FILE holds KEYID:SECRET)."
}

// readKeyFile reads and validates the key file to import. Its content is never part of an error.
func readKeyFile(path string) (akamapi.Key, error) {
	// a regular file only: a FIFO or a device would block the read (or never end)
	if st, err := os.Stat(path); err == nil && !st.Mode().IsRegular() {
		return akamapi.Key{}, errors.New("the key file is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return akamapi.Key{}, errors.New("cannot read the key file: " + ui.Sanitize(errors.Unwrap(err).Error()))
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyImportSize+1))
	if err != nil {
		return akamapi.Key{}, errors.New("cannot read the key file")
	}
	if len(b) > maxKeyImportSize {
		return akamapi.Key{}, errors.New("the key file is too large to be an API key file")
	}
	return akamapi.ParseKey(string(b))
}

// cmdKeyImport is `api-key import FILE`.
func (a *App) cmdKeyImport(args []string) error {
	if len(args) != 2 || args[0] != "import" || args[1] == "" {
		return usageErr(fmt.Sprintf("akam: api-key import takes one file (%s api-key import FILE; the file holds KEYID:SECRET)", Prog))
	}
	file := args[1]
	a.banner("Import an existing API key")
	ip, err := a.camNeedIP()
	if err != nil {
		return err
	}
	dest := a.apiKeyPath()
	if a.UI.Dry() {
		a.UI.Say("  WOULD read the key in " + file + " (format KEYID:SECRET, never shown), check it with ONE signed read-only call (GET /info) to http://" + ip + ":8092/akam/v1,")
		a.UI.Say("  and only if the camera accepts it, keep it in " + dest + " (0600). A key the camera refuses is not stored.")
		return nil
	}
	k, err := readKeyFile(file)
	if err != nil {
		return a.UI.Fail(ui.Sanitize(err.Error())+".", "the file holds one line, KEYID:SECRET (8 and 64 lower-case hex digits). Nothing was changed.")
	}
	a.Secrets.Add(hex.EncodeToString(k.Secret))
	if _, err := os.Stat(dest); err == nil {
		if !a.Opt.Yes && !a.UI.Interactive() {
			return a.UI.Fail("this PC already has an API key for this camera ("+dest+").", "run it in a terminal to be asked, or pass --yes to replace it.")
		}
	}
	ctx, cancel := context.WithTimeout(a.Ctx, 15*time.Second)
	in, err := a.camAPI(ip, k).Info(ctx)
	cancel()
	switch {
	case err == nil:
	case errors.Is(err, akamapi.ErrAuth):
		return a.UI.Fail("the camera refused this key (revoked, or the key of another camera). It was not stored.",
			"check the file, or make a key with "+Prog+" api-key (the 2K: key-2k).")
	case errors.Is(err, akamapi.ErrClosed):
		return a.UI.Fail("the camera does not answer its control API on port 8092 ("+ui.Sanitize(err.Error())+"): the key cannot be checked, so it was not stored.",
			"check that it is on and that the address is right, then run this command again.")
	default:
		return a.UI.Fail("the camera could not check the key ("+ui.Sanitize(err.Error())+"): it was not stored.", "run this command again in a moment.")
	}
	if _, serr := os.Stat(dest); serr == nil && !a.Opt.Yes {
		ok, qerr := a.UI.AskYN("This PC already has an API key for this camera (" + dest + "). Replace it with the one in " + file + "?")
		if qerr != nil || !ok {
			return a.UI.Fail("not confirmed.", "the key you have kept is unchanged.")
		}
	}
	if err := storeKey2K(dest, k); err != nil {
		return a.UI.Fail("the key could not be saved on this PC ("+ui.Sanitize(err.Error())+").", "nothing was changed on the camera.")
	}
	a.UI.Good(fmt.Sprintf("  API key %s accepted by the camera (%s, firmware %s) and saved in %s (the secret is not shown).",
		k.ID, ui.Sanitize(in.Model), ui.Sanitize(in.App), dest))
	a.UI.Say("  The settings commands, the options screens and update use it from now on. The file you gave is untouched: delete it if it is no longer needed.")
	if note := keyFileNote(runtime.GOOS); note != "" {
		a.UI.Say("  " + note)
	}
	return nil
}

// cmdKeyShow is `api-key show` (both cameras): print the API key of this PC for the camera, like `config show --reveal`:
// asked first (default No; --yes skips the question), on the screen only (UI.Reveal never reaches the log).
func (a *App) cmdKeyShow(args []string) error {
	if len(args) != 1 {
		return usageErr(fmt.Sprintf("akam: api-key show takes no argument (see %s help)", Prog))
	}
	a.banner("Show the API key of this PC for the camera")
	if a.UI.Dry() {
		a.UI.Say("  WOULD ask, then show the key kept in " + a.apiKeyPath() + " on the screen only (never in the log).")
		return nil
	}
	k, err := akamapi.LoadKey(a.apiKeyPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return a.UI.Fail("this PC has no API key for this camera.", "run: "+Prog+" api-key (the 2K: key-2k), or "+importKeyHint())
		}
		return a.UI.Fail("the API key cannot be read: "+ui.Sanitize(err.Error())+".", "")
	}
	a.Secrets.Add(hex.EncodeToString(k.Secret))
	if !a.Opt.Yes && !a.UI.Interactive() {
		return a.UI.Fail("showing the API key needs a terminal.", "run it in a terminal, or add --yes to show it without asking.")
	}
	if !a.Opt.Yes {
		a.UI.Warn("The API key of camera " + a.Cams.Name + " is about to be shown on this screen. Make sure nobody is looking and that you are not sharing or recording your screen.")
		if ok, _ := a.UI.AskYN("  Show it?"); !ok {
			a.UI.Say("  Nothing was shown.")
			return nil
		}
	}
	a.UI.Reveal("  On screen only: it is never written to the akam log. Clear your terminal when you are done.")
	a.UI.Reveal("  API key id:     " + k.ID)
	a.UI.Reveal("  API key secret: " + hex.EncodeToString(k.Secret))
	return nil
}
