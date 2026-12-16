package cli

import "sort"

// featuresOffer, at the end of an install or an update (after time sync), asks the same three yes/no questions as the setup of the 2K that the
// 1080p has too: the speaker, two-way audio and motion detection. All default to No (off, like every feature but SSH and RTSP). Person detection
// does not exist on the 1080p, so it is not asked. A No changes nothing on the camera; a Yes sends the SET over SSH (audio.out_enable,
// audio.talk_enable, motion.enabled), the same way "audio on" and "motion on" do.
func (a *App) featuresOffer(ip string) {
	a.UI.Blank()
	a.UI.Say("  Optional: speaker, two-way audio and motion detection. All off by default; change them later with " + Prog + " audio and " + Prog + " motion.")
	if a.UI.Dry() {
		a.UI.Say("  WOULD ask: Speaker output? [y/N] (default: No), then if yes: Two-way audio? [y/N], then: Motion detection? [y/N]")
		a.UI.Say("  WOULD then send over SSH on the camera, for each Yes: SET audio.out_enable 1, SET audio.talk_enable 1, SET motion.enabled 1")
		return
	}
	if !a.UI.Interactive() {
		a.UI.Say("  No terminal: the speaker, two-way audio and motion detection stay off.")
		return
	}
	set := a.askFeatures1080p()
	if len(set) == 0 {
		return
	}
	c, err := a.connectTools(ip)
	if err != nil {
		return
	}
	defer c.Close()
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, err := a.ctlSet(c, k, set[k]); err != nil {
			return
		}
	}
}

// askFeatures1080p asks the questions and returns the settings to write (nil when everything stays off).
func (a *App) askFeatures1080p() map[string]string {
	yes := func(q string) bool { ok, _ := a.UI.AskYN(q); return ok }
	set := map[string]string{}
	if yes("  Speaker output (off by default)?") {
		set["audio.out_enable"] = "1"
		if yes("  Two-way audio (talk through the stream; needs the stream password)?") {
			set["audio.talk_enable"] = "1"
		}
	}
	if yes("  Motion detection (off by default: where something moves in the picture, for Home Assistant)?") {
		set["motion.enabled"] = "1"
	}
	if len(set) == 0 {
		return nil
	}
	return set
}
