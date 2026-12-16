package cli

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Foohx/akam-fw/tools/assistant/internal/camera/akamapi"
	"github.com/Foohx/akam-fw/tools/assistant/internal/profile"
)

// akam config show --reveal [--all] [--yes]: the one place where the passwords and the Wi-Fi kept on this computer
// are printed. They are shown only on request, after a question (default No) unless --yes is given, on the screen
// only (UI.Reveal never reaches the log), and no other command prints them.

// revealConfirm asks before anything secret is shown. --yes (yes) is the explicit way to skip the question, for
// a script; without a terminal and without --yes nothing is shown.
func (a *App) revealConfirm(what string, yes bool) bool {
	if yes {
		return true
	}
	a.UI.Warn("The passwords and Wi-Fi of " + what + " are about to be shown on this screen. Make sure nobody is looking and that you are not sharing or recording your screen.")
	ok, _ := a.UI.AskYN("  Show them?")
	return ok
}

// cfgReveal prints the secrets kept for the current camera, for every camera (all) or for the global config.
func (a *App) cfgReveal(global, all, yes bool) error {
	type target struct{ title, name string }
	var ts []target
	what := "camera " + a.Cams.Name
	switch {
	case global:
		ts, what = []target{{"Global config (the default template for new cameras)", ""}}, "the global config"
	case all:
		for _, n := range a.Cams.Known() {
			ts = append(ts, target{"Camera " + n, n})
		}
		what = "every camera"
		if len(ts) == 0 {
			a.UI.Say("  No camera is registered on this computer yet.")
			return nil
		}
	default:
		ts = []target{{"Camera " + a.Cams.Name, a.Cams.Name}}
	}
	if a.UI.Dry() {
		a.UI.Say("  WOULD ask, then show the passwords and Wi-Fi of " + what + " on the screen only.")
		return nil
	}
	if !yes && !a.UI.Interactive() {
		return a.UI.Fail("showing passwords needs a terminal.", "run it in a terminal, or add --yes to show them without asking.")
	}
	if !a.revealConfirm(what, yes) {
		a.UI.Say("  Nothing was shown.")
		return nil
	}
	a.UI.Reveal("  On screen only: they are never written to the akam log. Clear your terminal when you are done.")
	for _, t := range ts {
		p := a.globalPlace()
		if t.name != "" {
			p = a.cameraPlace(t.name)
		}
		set, err := profile.Load(p, profile.Settings)
		if err != nil && !errors.Is(err, profile.ErrNone) {
			a.UI.Err(t.title + ": " + err.Error())
			continue
		}
		if set == nil {
			set = profile.New(profile.Settings)
		}
		sec, err := profile.LoadOrNew(p, profile.Secrets)
		if err != nil {
			a.UI.Err(t.title + ": " + err.Error())
			continue
		}
		for _, l := range a.revealLines(t.title, t.name, set, sec) {
			a.UI.Reveal(l)
		}
	}
	return nil
}

// revealLines is the block of one camera (or of the global config when name is "").
func (a *App) revealLines(title, name string, set, sec *profile.File) []string {
	val := func(v string) string {
		if v == "" {
			return "(not kept)"
		}
		return v
	}
	out := []string{"", title}
	if name != "" {
		model, ip := a.Cams.ReadKey(name, keyCameraModel), a.Cams.ReadKey(name, "camera_ip")
		if model == "" {
			model = "(unknown)"
		}
		if ip == "" {
			ip = "(unknown)"
		}
		out = append(out, "  Model:          "+model, "  Address:        "+ip)
	}
	out = append(out, "  Wi-Fi network:  "+val(sec.Get(profile.WifiSSID)), "  Wi-Fi password: "+val(sec.Get(profile.WifiPassword)))
	vu := sec.Get(profile.AuthPasswordUser)
	if vu == "" {
		vu = set.Get(profile.AuthUser)
	}
	out = append(out, "  Video user:     "+val(vu), "  Video password: "+val(sec.Get(profile.AuthPassword)))
	mh, mu := sec.Get(profile.MQTTPasswordHost), sec.Get(profile.MQTTPasswordUser)
	if mh == "" {
		mh = set.Get(profile.MQTTHost)
	}
	if mu == "" {
		mu = set.Get(profile.MQTTUser)
	}
	out = append(out, "  MQTT broker:    "+val(mh), "  MQTT user:      "+val(mu), "  MQTT password:  "+val(sec.Get(profile.MQTTPassword)))
	if name != "" {
		if k, err := akamapi.LoadKey(filepath.Join(a.Cams.DirOf(name), "api_key")); err == nil {
			out = append(out, "  API key id:     "+k.ID, "  API key secret: "+hex.EncodeToString(k.Secret))
		} else {
			out = append(out, "  API key:        (not kept)")
		}
	}
	if set.Has(profile.KeyKind) {
		k := set.Get(profile.KeyKind)
		if set.Has(profile.KeyPath) {
			k += " (" + set.Get(profile.KeyPath) + ")"
		}
		out = append(out, "  SSH key:        "+k+" (the private key is never shown)")
	}
	if n := len(sec.Extra); n > 0 {
		out = append(out, fmt.Sprintf("  %d key(s) of a newer akam are kept in the file and not shown.", n))
	}
	return out
}
