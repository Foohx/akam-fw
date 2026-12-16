package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The `build` command: build the 1080p firmware programs from the sources of a checkout, as the build step of the
// bash wizard (cmd_build in tools/wizard/lib/steps_host.sh) does. The chain stays in the repository scripts
// (tools/build/check_host.sh, bootstrap.sh, env.sh, the platform Makefile, tools/dropbear/build_dropbear.sh):
// this program only runs them in the same order and records the result (mode source) so the image step uses them.
// It covers the 1080p only, like the wizard: the card-less 2K has no source build here (its programs come from the kit).

const buildMarker = "tools/build/bootstrap.sh"

// sourceRoot returns the source checkout to build in: Hooks.SourceRoot, else the checkout this binary was started
// from (tools/assistant/bin/akam is three folders below the root) or the one the current folder is in.
func (a *App) sourceRoot() (string, bool) {
	var cands []string
	if a.Hooks.SourceRoot != "" {
		cands = append(cands, a.Hooks.SourceRoot)
	} else {
		if exe, err := os.Executable(); err == nil {
			if p, err := filepath.EvalSymlinks(exe); err == nil {
				exe = p
			}
			cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "..", ".."))
		}
		if wd, err := os.Getwd(); err == nil {
			for d := wd; ; d = filepath.Dir(d) {
				cands = append(cands, d)
				if filepath.Dir(d) == d {
					break
				}
			}
		}
	}
	for _, c := range cands {
		c = filepath.Clean(c)
		if st, err := os.Stat(filepath.Join(c, filepath.FromSlash(buildMarker))); err == nil && st.Mode().IsRegular() {
			if st, err := os.Stat(filepath.Join(c, "platforms", "anyka-ak3918", "Makefile")); err == nil && st.Mode().IsRegular() {
				return c, true
			}
		}
	}
	return "", false
}

// buildCmd is one command of the build, shown and run the way the wizard's run_cmd does.
type buildCmd struct {
	shown string
	args  []string
}

func shellWord(s string) string {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:=@%+,-", r))
	}) {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

func buildCmds(root string) []buildCmd {
	q := shellWord(root)
	return []buildCmd{
		{"bash " + q + "/tools/build/bootstrap.sh", []string{"bash", filepath.Join(root, "tools/build/bootstrap.sh")}},
		{"bash -c 'cd " + q + " && . tools/build/env.sh && make -C platforms/anyka-ak3918 akamd flash_tool'",
			[]string{"bash", "-c", "cd " + shellWord(root) + " && . tools/build/env.sh && make -C platforms/anyka-ak3918 akamd flash_tool"}},
		{"bash " + q + "/tools/dropbear/build_dropbear.sh", []string{"bash", filepath.Join(root, "tools/dropbear/build_dropbear.sh")}},
	}
}

// runBuildCmd runs one command with the output and input of this run; ro is run_ro (it runs in a rehearsal too).
func (a *App) runBuildCmd(root, shown string, args []string, ro bool) (int, error) {
	if a.UI.Dry() && !ro {
		a.UI.Say("  WOULD run: " + shown)
		return 0, nil
	}
	if ro {
		a.UI.Say("  Running (read-only): " + shown)
	} else {
		a.UI.Say("  Running: " + shown)
	}
	a.Log.Line("CMD %s", shown)
	c := exec.CommandContext(a.Ctx, args[0], args[1:]...)
	c.Dir = root
	c.Stdin, c.Stdout, c.Stderr = a.Streams.In, a.Streams.Out, a.Streams.Err
	err := c.Run()
	rc := 0
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		rc = ee.ExitCode()
	default:
		rc = 127
		fmt.Fprintln(a.Streams.Err, err.Error())
	}
	a.Log.Line("RC %d", rc)
	return rc, nil
}

func (a *App) cmdBuild() error {
	if err := a.stepNeed("get-kit"); err != nil {
		return err
	}
	a.stepBanner("get-kit")
	a.UI.Say("  Building from source (optional path; needs more tools, takes longer).")
	if runtime.GOOS != "linux" {
		return a.UI.Fail("building from source needs Linux (or WSL): the build scripts and the cross toolchain are Linux only.",
			fmt.Sprintf("use the prebuilt kit on this computer: %s get-kit", Prog))
	}
	root, ok := a.sourceRoot()
	if !ok {
		return a.UI.Fail("no source checkout found: the build runs the scripts of the repository (tools/build, platforms/anyka-ak3918).",
			fmt.Sprintf("run %s from a checkout of the repository (tools/assistant/bin/akam, or from inside it); nothing was changed.", Prog))
	}
	check := filepath.Join(root, "tools/build/check_host.sh")
	shown := "bash " + shellWord(check) + " --profile build"
	if rc, _ := a.runBuildCmd(root, shown, []string{"bash", check, "--profile", "build"}, true); rc != 0 {
		return a.UI.Fail("build tools are missing.", "run the install command printed above yourself, then retry.")
	}
	for _, bc := range buildCmds(root) {
		if rc, _ := a.runBuildCmd(root, bc.shown, bc.args, false); rc != 0 {
			return a.UI.Fail(fmt.Sprintf("the build command failed (exit %d): %s", rc, bc.shown),
				"read the messages above, fix the cause, then run the build again; nothing was written to any camera.")
		}
	}
	if err := a.St.SetMany([][2]string{{"mode", "source"}, {"kit_path", ""}, {"kit_sha", "source"}}); err != nil {
		return a.UI.Fail("cannot record the build: "+err.Error(), "")
	}
	_ = a.St.MarkDone("get-kit")
	a.UI.Good("  Binaries built from source. The image step will use them.")
	return nil
}
