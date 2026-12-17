package cli

import (
	"strings"
)

// 1080p installation older than 0.1.0: the first scripts named the camera program ak_rtsp (or camyn) and left no
// version. The program name is what tells (read only, one `ls` over SSH); the update itself works as for any camera.

// pre010Programs reads which camera program names exist on the camera. ok is false when the camera could not be asked.
func (a *App) pre010Programs(ip string) (akamd, old bool, ok bool) {
	c, err := a.dial(ip)
	if err != nil {
		return false, false, false
	}
	defer c.Close()
	r, err := a.run(c, remoteProgProbe, nil, "")
	if err != nil {
		return false, false, false
	}
	for _, l := range strings.Split(string(r.Stdout), "\n") {
		switch strings.TrimSpace(l) {
		case "/usr/bin/akamd":
			akamd = true
		case "/usr/bin/ak_rtsp", "/usr/bin/camyn":
			old = true
		}
	}
	return akamd, old, true
}

// warnPre010 says, once per run, that the 1080p camera at ip runs an installation older than 0.1.0 and what to do.
// It only reads. It returns whether such an installation was found.
func (a *App) warnPre010(ip string) bool {
	if a.UI.Dry() || a.pre010Said {
		return false
	}
	akamd, old, ok := a.pre010Programs(ip)
	if !ok || akamd || !old {
		return false
	}
	a.pre010Said = true
	a.UI.Blank()
	a.UI.Warn("Installation older than 0.1.0 detected: this camera runs an image made by the first scripts (its program is still named ak_rtsp or camyn, not akamd).")
	a.UI.Say("  It reports no Akam version to this assistant. Nothing about the camera has to be redone: the SSH update works from it.")
	a.UI.Say("  - Build the new image with the bash wizard until the Go builder is validated (./akam step image), then: " + Prog + " update --image FILE.")
	a.UI.Say("  - Settings and options need the API key: if the scripts made one, " + importKeyHint())
	a.UI.Say("  - Details: docs/troubleshooting.md, \"Updating an installation older than 0.1.0\".")
	return true
}
