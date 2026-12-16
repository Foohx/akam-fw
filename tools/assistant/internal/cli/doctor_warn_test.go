package cli_test

import (
	"path/filepath"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
)

// A privacy setting that could not be applied is not an error, but doctor must tell the user.
func TestDoctorShowsPrivacyWarnings(t *testing.T) {
	e := newEnv(t)
	missing := filepath.Join(t.TempDir(), "gone", "key")
	fsutil.PrivateFile(missing) // chmod/ACL of a missing file fails: recorded as a warning
	r := e.run("", "doctor")
	expectRC(t, r, 0)
	contains(t, r.out+r.err, "could not restrict access to "+missing)
}
