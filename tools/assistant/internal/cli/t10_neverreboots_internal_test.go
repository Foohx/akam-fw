package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// rebootWords are the commands that restart, power off or halt a machine, or reach the hardware
// watchdog or the magic SysRq key.
var rebootWords = regexp.MustCompile(`(?i)(^|[\s;&|(` + "`" + `'"$/])(reboot|poweroff|halt|shutdown|init\s+[06]|telinit|watchdog|sysrq)([\s;&|)` + "`" + `'"-]|$)`)

// TestNeverReboots (specs/installer.md, section 12): the assistant never reboots or power-cycles a camera. (1) Every remote
// command it can build or send, and every fixed command string, passes the allow-list of remote.go and
// holds no reboot word; the one process it kills is the video service, by its exact command. (2) No
// string literal of the code that talks to the camera starts a reboot, a halt, a watchdog or SysRq
// command, so a new command string cannot slip in unnoticed (messages that tell the user to power-cycle
// by hand are prose, not commands).
func TestNeverReboots(t *testing.T) {
	cmds := append(allRemoteCommands(), restartVideoCmd, remoteMtdList, remoteKernelInfo, remoteHwcheckPut, remoteHwcheckRun,
		remotePreflightPut, remotePreflightRun, remoteOnvifFlag, remoteAuthkeysPut, remoteAuthkeysAdd, remoteAuthkeysRemove, remoteAuthkeysCard,
		remoteWifiPut, remoteWifiList, remoteWifiAdd, remoteWifiRemove, remoteWifiRemoveForce, remoteWifiConfirm)
	for _, c := range cmds {
		if why := forbiddenRemote(c); why != "" {
			t.Errorf("%q is refused by the allow-list: %s", c, why)
		}
		if rebootWords.MatchString(c) {
			t.Errorf("%q holds a reboot word", c)
		}
	}
	for _, c := range []string{"reboot", "/sbin/reboot", "poweroff", "halt", "shutdown -h now", "init 6", "busybox reboot", "echo b > /proc/sysrq-trigger",
		"cat /dev/watchdog", restartVideoCmd + "; reboot"} {
		if forbiddenRemote(c) == "" {
			t.Errorf("the allow-list lets %q through", c)
		}
	}
	// (2) the source of everything that sends a command to the camera
	var files []string
	for _, pat := range []string{"*.go", "../camera/ctl/*.go", "../camera/ssh/*.go", "../camera/telnet/*.go"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	if len(files) < 20 {
		t.Fatalf("source files found: %d", len(files))
	}
	lit := regexp.MustCompile("\"((?:[^\"\\\\\\n]|\\\\.)*)\"|`([^`]*)`")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		// the one exception (specs/installer.md, section 12): the body of sendReboot in reboot.go
		exLo, exHi := 0, 0
		if filepath.Base(f) == "reboot.go" {
			exLo, exHi = funcLines(t, f, "sendReboot")
		}
		for n, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if n+1 >= exLo && n+1 <= exHi && exLo > 0 {
				continue
			}
			for _, m := range lit.FindAllStringSubmatch(line, -1) {
				s := m[1] + m[2]
				// a command starts with the word, or chains it after ; && | $( or a backquote
				if regexp.MustCompile("^\\s*(reboot|poweroff|halt|shutdown|init\\s+[06]|telinit)(\\s|$)|(;|&&|\\|\\||\\||\\$\\(|`)\\s*(reboot|poweroff|halt|shutdown|telinit)(\\s|;|$)|sysrq|/dev/watchdog").MatchString(s) {
					t.Errorf("%s:%d: string literal %q looks like a reboot or halt command", f, n+1, s)
				}
			}
		}
	}
}

// funcLines is the first and last line of a function of a Go file.
func funcLines(t *testing.T, file, name string) (lo, hi int) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == name {
			return fset.Position(fd.Pos()).Line, fset.Position(fd.End()).Line
		}
	}
	t.Fatalf("%s has no function %s", file, name)
	return 0, 0
}

// callers lists, for every non-test Go file of the package, the functions that call name.
func callers(t *testing.T, name string) []string {
	t.Helper()
	var out []string
	m, _ := filepath.Glob("*.go")
	for _, f := range m {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := ce.Fun.(type) {
				case *ast.SelectorExpr:
					if fn.Sel.Name == name {
						out = append(out, fd.Name.Name)
					}
				case *ast.Ident:
					if fn.Name == name {
						out = append(out, fd.Name.Name)
					}
				}
				return true
			})
			// a function value taken without a call would be a second way in
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if se, ok := n.(*ast.SelectorExpr); ok && se.Sel.Name == name {
					if !isCallee(fd.Body, se) {
						out = append(out, fd.Name.Name+" (as a value)")
					}
				}
				return true
			})
		}
	}
	return out
}

func isCallee(body *ast.BlockStmt, se *ast.SelectorExpr) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if ce, ok := n.(*ast.CallExpr); ok && ce.Fun == ast.Expr(se) {
			found = true
		}
		return true
	})
	return found
}

// TestOnlyTheRebootScreenReachesTheReboot: the reboot command is sent by sendReboot only, which only
// rebootConfirmed calls, which only the screen 11c flow (rebootScreen) calls, which only the control screen
// opens. Update, install, options, ctl and every other flow have no path to it.
func TestOnlyTheRebootScreenReachesTheReboot(t *testing.T) {
	for _, c := range []struct{ fn, want string }{
		{"sendReboot", "rebootConfirmed"},
		{"rebootConfirmed", "rebootScreen"},
		{"rebootScreen", "controlScreen"},
	} {
		if got := strings.Join(callers(t, c.fn), ","); got != c.want {
			t.Errorf("%s is reached from %q, want only %q", c.fn, got, c.want)
		}
	}
	// the literal exists once, in sendReboot, and is exactly the command
	b, _ := os.ReadFile("reboot.go")
	lo, hi := funcLines(t, "reboot.go", "sendReboot")
	lines := strings.Split(string(b), "\n")
	n := 0
	for i, l := range lines {
		if strings.Contains(l, `"reboot"`) && !strings.HasPrefix(strings.TrimSpace(l), "//") {
			n++
			if i+1 < lo || i+1 > hi {
				t.Errorf("reboot.go:%d holds the reboot literal outside sendReboot", i+1)
			}
		}
	}
	if n != 1 {
		t.Errorf("the reboot literal appears %d times in reboot.go, want 1", n)
	}
	// the reboot word is typed: nothing else is accepted and nothing is sent
	sent := 0
	a := &App{Hooks: Hooks{Reboot: func(string) error { sent++; return nil }}}
	for _, w := range []string{"", "Reboot", "reboot ", "yes", "y", "restart"} {
		if err := a.rebootConfirmed("192.0.2.1", w); err == nil {
			t.Errorf("%q was accepted as the word", w)
		}
	}
	if sent != 0 {
		t.Errorf("%d restarts without the word", sent)
	}
}
