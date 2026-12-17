package cli

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
)

func TestPre010DetectionMessage(t *testing.T) {
	a, out, _ := asksApp("", false, false, true)
	a.sayPre010("")
	got := out.String()
	for _, w := range []string{"Installation older than 0.1.0 detected", "akam2k_rtsp or ak_rtsp", "reports no Akam version", "byte for byte"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

// With a recorded current image nothing is asked and the camera is not touched (no dial is possible: App has none).
func TestAdoptSkippedWhenTheImageIsRecorded(t *testing.T) {
	st := appfs.ImageStore{Dir: t.TempDir()}
	img := make([]byte, appfs.PartitionSize)
	if err := st.SetCurrent(img, appfs.ImageMeta{SHA256: fmt.Sprintf("%x", sha256.Sum256(img))}); err != nil {
		t.Fatal(err)
	}
	a, out, _ := asksApp("", false, false, true)
	if err := a.adoptCurrent2K("192.0.2.10", t.TempDir(), "", st); err != nil || out.Len() != 0 {
		t.Fatalf("err=%v out=%q", err, out.String())
	}
}
