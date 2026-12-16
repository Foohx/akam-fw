package cli

import (
	"strings"
	"testing"
)

// The detection questions of the install-time setup of the 2K: person detection and motion detection are off by default and independent (the motion reads the picture channel, which runs anyway for the scene check), so two questions offer
// to turn them on; the sensitivity keeps the camera's own (5)
// on an empty answer. The detection lands in akam.conf (detect=1), the motion in the settings file of the card like the speaker and picture answers.

// speaker no, saturation / denoise / nr2 / wdr keep the camera's own.
const setupNoPicture = setupNoServices + "n\n\n\n\n\n"

func TestAskSetup2KDetectionAndMotionOffByDefault(t *testing.T) {
	a, out := setupApp(setupNoPicture + "n\nn\n")
	s, err := a.askSetup2K()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if s != nil && (s.Detect || len(s.Settings) != 0) {
		t.Errorf("two refusals must write nothing: %+v", s)
	}
}

func TestAskSetup2KPersonDetectionOnly(t *testing.T) {
	// person detection yes, motion no: akam.conf detect=1 only, no motion setting
	a, out := setupApp(setupNoPicture + "y\nn\n")
	s, err := a.askSetup2K()
	if err != nil || s == nil {
		t.Fatalf("%v %v\n%s", s, err, out)
	}
	if !s.Detect || len(s.Settings) != 0 {
		t.Errorf("settings %+v", s)
	}
	files, ferr := s.Files()
	if ferr != nil || !strings.Contains(string(files["akam.conf"]), "detect=1\n") || files["settings"] != nil {
		t.Errorf("files: %q %v", files, ferr)
	}
}

func TestAskSetup2KMotionWithoutPersonDetection(t *testing.T) {
	// person detection no, motion yes: the motion needs no person detection; sensitivity keeps the camera's own
	a, out := setupApp(setupNoPicture + "n\ny\n\n")
	s, err := a.askSetup2K()
	if err != nil || s == nil {
		t.Fatalf("%v %v\n%s", s, err, out)
	}
	if s.Detect || s.Settings["motion.enabled"] != "1" || len(s.Settings) != 1 {
		t.Errorf("settings %+v", s)
	}
	files, ferr := s.Files()
	if ferr != nil || string(files["settings"]) != "motion.enabled=1\n" || files["akam.conf"] != nil {
		t.Errorf("files: %q %v", files, ferr)
	}
}

func TestAskSetup2KMotionSensitivity(t *testing.T) {
	// motion on; a refused 11 is asked again; 8
	a, out := setupApp(setupNoPicture + "n\ny\n11\n8\n")
	s, err := a.askSetup2K()
	if err != nil || s == nil {
		t.Fatalf("%v %v\n%s", s, err, out)
	}
	if s.Settings["motion.sensitivity"] != "8" || s.Settings["motion.enabled"] != "1" {
		t.Errorf("settings %v", s.Settings)
	}
	files, _ := s.Files()
	if string(files["settings"]) != "motion.enabled=1\nmotion.sensitivity=8\n" {
		t.Errorf("files: %q", files)
	}
}
