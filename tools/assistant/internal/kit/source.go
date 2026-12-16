package kit

// The release source: the GitHub owner/name the kits are downloaded from (the official one by default). It is
// remembered in the assistant's user state. A kit from any source is verified the same way (SHA256SUMS).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
)

// SourceFile is the name of the file that remembers the chosen release source.
const SourceFile = "release_source"

var (
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9]|-[A-Za-z0-9]){0,38}$`)
	repoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// ValidRepo reports whether s is a GitHub "owner/name": nothing else can reach the download address (no scheme,
// host, port, user, query, fragment, backslash, percent-encoding, "." or "..").
func ValidRepo(s string) bool {
	o, n, ok := strings.Cut(s, "/")
	if !ok || !ownerRe.MatchString(o) || !repoRe.MatchString(n) {
		return false
	}
	return n != "." && n != ".." && !strings.Contains(n, "..")
}

// ReadSource returns the remembered release source ("" for the official one).
func ReadSource(base string) (string, error) {
	b, err := os.ReadFile(filepath.Join(base, SourceFile))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if s != "" && !ValidRepo(s) {
		return "", fmt.Errorf("%s does not hold a valid owner/name", SourceFile)
	}
	return s, nil
}

// WriteSource remembers repo; "" (or the official one, the caller decides) removes the file.
func WriteSource(base, repo string) error {
	p := filepath.Join(base, SourceFile)
	if repo == "" {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !ValidRepo(repo) {
		return errors.New("not a valid owner/name")
	}
	if err := fsutil.PrivateMkdir(base); err != nil {
		return err
	}
	return fsutil.AtomicWrite(p, []byte(repo+"\n"), 0o600)
}
