package backups

import (
	"path"
	"regexp"
	"strings"
)

// Secrets in the files of a backup (the CONFIG partition and /etc of the APP hold Wi-Fi keys, ONVIF
// passwords, password hashes). The viewer hides their values; showing them is a typed confirmation of
// the user and never reaches a log.

// secretName matches the name of a setting that holds a secret.
var secretName = regexp.MustCompile(`(?i)(psk|pass|secret|token|private|credential|hash|^key$|[_.-]key$|apikey)`)

// assign matches `name = value`, `name=value` and `"name": "value"`.
var (
	assignRe = regexp.MustCompile(`^(\s*)([A-Za-z0-9_.\-]+)(\s*=\s*)(.*)$`)
	jsonRe   = regexp.MustCompile(`^(\s*"?)([A-Za-z0-9_.\-]+)("?\s*:\s*)(.*)$`)
)

// maskValue replaces a value by bullets of the same length (at least 8, at most 24), keeping quotes.
func maskValue(v string) string {
	q := ""
	t := strings.TrimRight(v, ", ")
	if len(t) >= 2 && (t[0] == '"' || t[0] == '\'') && t[len(t)-1] == t[0] {
		q = string(t[0])
		t = t[1 : len(t)-1]
	}
	n := min(max(len([]rune(t)), 8), 24)
	return q + strings.Repeat("•", n) + q
}

// secretFile reports a file whose lines are `name:hash:...` (passwd, shadow).
func secretFile(name string) bool {
	b := strings.ToLower(path.Base(name))
	return b == "passwd" || b == "shadow" || b == "passwd-" || b == "shadow-"
}

// MaskLine hides the secret of one line of a text file (name is the path of the file); it says whether
// something was hidden. Comment lines and empty values are left alone.
func MaskLine(name, line string) (string, bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
		return line, false
	}
	if secretFile(name) {
		f := strings.Split(line, ":")
		if len(f) >= 2 && f[1] != "" && f[1] != "x" && f[1] != "*" && f[1] != "!" && f[1] != "!!" && f[1] != "!*" {
			f[1] = maskValue(f[1])
			return strings.Join(f, ":"), true
		}
		return line, false
	}
	for _, re := range []*regexp.Regexp{assignRe, jsonRe} {
		if m := re.FindStringSubmatch(line); m != nil && secretName.MatchString(m[2]) && strings.TrimSpace(m[4]) != "" && strings.Trim(strings.TrimSpace(m[4]), `"',`) != "" {
			return m[1] + m[2] + m[3] + maskValue(m[4]), true
		}
	}
	return line, false
}

// HasSecrets reports whether any line of text holds a value MaskLine would hide.
func HasSecrets(name, text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if _, hid := MaskLine(name, strings.TrimRight(l, "\r")); hid {
			return true
		}
	}
	return false
}
