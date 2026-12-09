package cli_test

import (
	"strings"
	"testing"
)

// The 1080p motion rows (motion.enabled, motion.sensitivity) in the saved config applied to a camera: the fake camera answers like the firmware
// (enabled 0|1, sensitivity 1..10). Not yet verified on a real 1080p camera.

func TestConfigAppliesMotionOfATemplate(t *testing.T) {
	e := cfgEnv(t)
	e.writeCfg(e.globalPlace(), "motion.enabled", "1", "motion.sensitivity", "8")
	r := e.cr("y\n\n", "config", "apply", "--global")
	expectRC(t, r, 0)
	contains(t, r.out, "Motion detection", "WILL send: SET motion.enabled 1", "applied")
	if got := sets(e); !strings.Contains(got, "SET motion.enabled 1") || !strings.Contains(got, "SET motion.sensitivity 8") {
		t.Errorf("sets: %s", got)
	}
	if e.cam.CtlValue("motion.enabled") != "1" || e.cam.CtlValue("motion.sensitivity") != "8" {
		t.Error("the camera does not have the motion settings of the config")
	}
	r = e.cr("", "config", "apply", "--global")
	contains(t, r.out, "Nothing to change")
}

func TestConfigSaveRecordsMotionOfTheCamera(t *testing.T) {
	e := cfgEnv(t)
	e.cam.SetCtl("motion.enabled", "1")
	e.cam.SetCtl("motion.sensitivity", "7")
	r := e.cr("\n", "config", "save-global")
	expectRC(t, r, 0)
	g := e.loadCfg(e.globalPlace())
	if g.Get("motion.enabled") != "1" || g.Get("motion.sensitivity") != "7" {
		t.Errorf("motion.enabled = %q, motion.sensitivity = %q", g.Get("motion.enabled"), g.Get("motion.sensitivity"))
	}
}
