//go:build akamtest

package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCheckout makes a source tree whose build scripts only append their name to build.log (no real build):
// check_host.sh exits with checkRC, bootstrap.sh with bootRC; env.sh defines a make function that logs its words.
func fakeCheckout(t *testing.T, checkRC, bootRC int) (root, logFile string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("build runs on Linux only")
	}
	root = t.TempDir()
	logFile = filepath.Join(root, "build.log")
	w := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rc := func(n int) string { return string(rune('0' + n)) }
	w("tools/build/check_host.sh", "echo \"check_host $*\" >> '"+logFile+"'\nexit "+rc(checkRC)+"\n")
	w("tools/build/bootstrap.sh", "echo bootstrap >> '"+logFile+"'\nexit "+rc(bootRC)+"\n")
	w("tools/build/env.sh", "make() { echo \"make $*\" >> '"+logFile+"'; }\n")
	w("platforms/anyka-ak3918/Makefile", "")
	w("tools/dropbear/build_dropbear.sh", "echo dropbear >> '"+logFile+"'\n")
	return root, logFile
}

func buildLog(t *testing.T, p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

const doctorDone = "step_doctor_done=2026-11-11T00:00:00Z\n"

func TestBuildRunsTheRepositoryScriptsInOrder(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 0, 0)
	e.srcRoot = root
	e.writeState(doctorDone)
	r := e.run("", "build")
	expectRC(t, r, 0)
	want := "check_host --profile build|bootstrap|make -C platforms/anyka-ak3918 akamd flash_tool|dropbear"
	if got := strings.ReplaceAll(buildLog(t, lg), "\n", "|"); got != want {
		t.Errorf("scripts run:\n got %s\nwant %s", got, want)
	}
	contains(t, r.out, "Building from source", "Running (read-only): ", "Running: ", "Binaries built from source. The image step will use them.")
	if e.readState("mode") != "source" || e.readState("kit_sha") != "source" || e.readState("step_get_kit_done") == "" {
		t.Errorf("the build was not recorded as the get-kit step in source mode: %q", e.logText())
	}
	if e.readState("kit_path") != "" {
		t.Error("kit_path must be empty after a source build")
	}
}

func TestBuildDryRunOnlyChecksTheHost(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 0, 0)
	e.srcRoot = root
	if err := os.MkdirAll(e.state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.state, "state.dry"), []byte(doctorDone), 0o600); err != nil {
		t.Fatal(err)
	}
	r := e.run("", "--dry-run", "build")
	expectRC(t, r, 0)
	contains(t, r.out, "REHEARSAL (--dry-run)", "WOULD run: bash ", "bootstrap.sh", "build_dropbear.sh")
	// like the wizard's run_ro: the host check is read-only and runs even in a rehearsal; nothing else does
	if got := buildLog(t, lg); got != "check_host --profile build" {
		t.Errorf("a rehearsal ran: %q", got)
	}
	if e.readState("mode") == "source" {
		t.Error("a rehearsal recorded a source build in the real state")
	}
}

func TestBuildMissingToolsStopsBeforeAnyBuild(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 1, 0)
	e.srcRoot = root
	e.writeState(doctorDone)
	r := e.run("", "build")
	expectRC(t, r, 1)
	contains(t, r.err+r.out, "build tools are missing.", "run the install command printed above yourself")
	if got := buildLog(t, lg); got != "check_host --profile build" {
		t.Errorf("the build ran with tools missing: %q", got)
	}
	if e.readState("mode") == "source" {
		t.Error("a failed build was recorded")
	}
}

func TestBuildFailingStepStopsAndIsNotRecorded(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 0, 3)
	e.srcRoot = root
	e.writeState(doctorDone)
	r := e.run("", "build")
	expectRC(t, r, 1)
	contains(t, r.err, "the build command failed (exit 3)", "bootstrap.sh")
	if got := strings.ReplaceAll(buildLog(t, lg), "\n", "|"); got != "check_host --profile build|bootstrap" {
		t.Errorf("steps after the failure ran: %q", got)
	}
	if e.readState("mode") == "source" || e.readState("step_get_kit_done") != "" {
		t.Error("a failed build was recorded as done")
	}
}

func TestBuildNeedsDoctorFirst(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 0, 0)
	e.srcRoot = root
	r := e.run("", "build")
	expectRC(t, r, 1)
	contains(t, r.err, "step 'get-kit' needs these steps first: doctor")
	if buildLog(t, lg) != "" {
		t.Error("scripts ran although doctor was not done")
	}
}

func TestBuildWithoutCheckoutExplains(t *testing.T) {
	e := newEnv(t)
	e.srcRoot = t.TempDir() // a folder that is not a checkout
	e.writeState(doctorDone)
	r := e.run("", "build")
	expectRC(t, r, 1)
	contains(t, r.err, "no source checkout found")
}

func TestBuildIsRefusedForThe2K(t *testing.T) {
	e := newEnv(t)
	root, lg := fakeCheckout(t, 0, 0)
	e.srcRoot = root
	e.writeState("camera_model=" + rotModel + "\n" + doctorDone)
	r := e.run("", "build")
	expectRC(t, r, 1)
	contains(t, r.err, "'build' is not yet supported for this model")
	if buildLog(t, lg) != "" {
		t.Error("the build ran for a 2K")
	}
}
