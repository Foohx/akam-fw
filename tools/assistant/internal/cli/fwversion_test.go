package cli_test

import (
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/testfake"
)

// Since 0.2.0 the camera reports its release number (the text of the VERSION file of its image) as fw.version, not
// the build id "b35-2af81c5". The downgrade gate reads it from there.
func TestCameraReportingItsReleaseNumber(t *testing.T) {
	w := newFwWorldKit(t, relList(relJSON("v2.0.0", false, false), relJSON("v1.0.0", false, false)), "", "",
		func(o *testfake.Options) { o.FwVersion = "2.0.0" })
	// no fw_version in the state, no manifest: only fw.version says it. 2 = Akam 1.0.0 -> downgrade, Enter = No, 6 = Back
	r := w.update("2\n\n6\n10\n")
	contains(t, r.out+r.err, "the camera runs: 2.0.0)", "1) Akam 2.0.0 (latest)  - on the camera now", "this is a downgrade.")
	notContains(t, r.out+r.err, "installed here")
	if w.api.kitHits() != 0 {
		t.Error("a refused downgrade downloaded")
	}
	w.unchanged(t)
}

// An image without a valid VERSION file reports "unknown": that is no version at all, never a number. The assistant
// then falls back to what the image manifest says, like with a build id.
func TestCameraReportingUnknownFallsBackToItsManifest(t *testing.T) {
	w := newFwWorldKit(t, relList(relJSON("v2.0.0", false, false), relJSON("v1.0.0", false, false)), "", "",
		func(o *testfake.Options) { o.FwVersion = "unknown" }, withManifest("akam_version=2.0.0\n"))
	r := w.update("2\n\n6\n10\n")
	contains(t, r.out+r.err, "Akam 2.0.0)", "this is a downgrade.")
	w.unchanged(t)
}
