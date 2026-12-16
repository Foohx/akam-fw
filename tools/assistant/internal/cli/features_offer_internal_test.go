package cli

import (
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"reflect"
	"strings"
	"testing"
)

// The speaker, two-way audio and motion questions at the end of a 1080p install (the same wording as the setup of the 2K, no person detection).

func TestAskFeatures1080pDefaultsToNothing(t *testing.T) {
	for _, in := range []string{"\n\n", "n\nn\n", "", "no\nno\n"} {
		a, out := setupApp(in)
		if got := a.askFeatures1080p(); got != nil {
			t.Errorf("%q: %v", in, got)
		}
		if strings.Contains(out.String(), "Person detection") {
			t.Errorf("person detection does not exist on the 1080p:\n%s", out)
		}
	}
}

func TestAskFeatures1080pSpeakerAndTalk(t *testing.T) {
	a, _ := setupApp("y\ny\nn\n")
	want := map[string]string{"audio.out_enable": "1", "audio.talk_enable": "1"}
	if got := a.askFeatures1080p(); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestAskFeatures1080pTalkIsOnlyAskedWithTheSpeaker(t *testing.T) {
	// speaker no: the next answer is for the motion question
	a, out := setupApp("n\ny\n")
	got := a.askFeatures1080p()
	if !reflect.DeepEqual(got, map[string]string{"motion.enabled": "1"}) || strings.Contains(out.String(), "Two-way audio") {
		t.Errorf("%v\n%s", got, out)
	}
}

func TestAskFeatures1080pSpeakerWithoutTalk(t *testing.T) {
	a, _ := setupApp("y\nn\nn\n")
	if got := a.askFeatures1080p(); !reflect.DeepEqual(got, map[string]string{"audio.out_enable": "1"}) {
		t.Errorf("%v", got)
	}
}

func TestFeaturesOfferDryWritesNothing(t *testing.T) {
	a, out := setupApp("")
	a.UI.(*ui.Plain).DryRun = true
	a.featuresOffer("")
	if !strings.Contains(out.String(), "WOULD ask: Speaker output?") {
		t.Errorf("%s", out)
	}
}
