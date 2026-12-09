package cli

import "testing"

// The motion questions of the install-time setup of the 2K: asked last, the detection is on by default, so the question offers to turn it off;
// the sensitivity keeps the camera's own (5) on an empty answer. Both land in the settings file of the card like the speaker and picture answers.

// speaker no, saturation / denoise / nr2 / wdr keep the camera's own.
const setupNoPicture = setupNoServices + "n\n\n\n\n\n"

func TestAskSetup2KMotionOff(t *testing.T) {
	a, out := setupApp(setupNoPicture + "y\n")
	s, err := a.askSetup2K()
	if err != nil || s == nil {
		t.Fatalf("%v %v\n%s", s, err, out)
	}
	if s.Settings["motion.enabled"] != "0" || len(s.Settings) != 1 {
		t.Errorf("settings %v", s.Settings)
	}
	files, ferr := s.Files()
	if ferr != nil || string(files["settings"]) != "motion.enabled=0\n" {
		t.Errorf("files: %q %v", files, ferr)
	}
}

func TestAskSetup2KMotionSensitivity(t *testing.T) {
	// keep it on; a refused 11 is asked again; 8
	a, out := setupApp(setupNoPicture + "n\n11\n8\n")
	s, err := a.askSetup2K()
	if err != nil || s == nil {
		t.Fatalf("%v %v\n%s", s, err, out)
	}
	if s.Settings["motion.sensitivity"] != "8" {
		t.Errorf("settings %v", s.Settings)
	}
	if _, ok := s.Settings["motion.enabled"]; ok {
		t.Errorf("motion stays on: nothing to write for it: %v", s.Settings)
	}
	files, _ := s.Files()
	if string(files["settings"]) != "motion.sensitivity=8\n" {
		t.Errorf("files: %q", files)
	}
}

func TestAskSetup2KMotionDefaultsKeepTheCamerasOwn(t *testing.T) {
	a, _ := setupApp(setupNoPicture + "n\n\n")
	s, err := a.askSetup2K()
	if err != nil {
		t.Fatal(err)
	}
	if s != nil && len(s.Settings) != 0 {
		t.Errorf("an empty answer must write nothing: %v", s.Settings)
	}
}
