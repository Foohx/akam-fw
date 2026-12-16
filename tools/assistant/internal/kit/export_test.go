package kit

import (
	"context"
	"io"
)

// Test seams of verify.go, visible to the external test package only.

// SetSymlink makes os.Symlink fail (or be replaced) for this verification.
func (o *Options) SetSymlink(f func(oldname, newname string) error) { o.symlink = f }

// SetIsLocal replaces filepath.IsLocal (a fake for Windows rules).
func (o *Options) SetIsLocal(f func(string) bool) { o.isLocal = f }

// SetModesMatter switches the mode comparison of directory mode and returns the previous value.
func SetModesMatter(v bool) bool { old := modesMatter; modesMatter = v; return old }

// NewLimitReader is the 1 GiB backstop with a small limit.
func NewLimitReader(r io.Reader, left int64) io.Reader { return &limitReader{r: r, left: left} }

// Get does one GET (redirects followed) and reads the body, capped at max bytes.
func Get(ctx context.Context, c *Client, url string, max int64) (int, []byte, error) {
	resp, err := c.get(ctx, url)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	return resp.StatusCode, b, err
}

// ParseReleases is a test helper (the program reads the paged answer through ListReleases): it keeps
// the usable firmware releases of one API page for one camera model, newest version first. A release is kept when it is not a draft, its tag is exactly firmware-vX.Y.Z, it carries
// akam-kit-<model>-X.Y.Z.tar.xz and SHA256SUMS, and (unless includePre) it is not marked as a
// prerelease. A release without a kit for this model (an older release, or a model that was dropped) is simply
// not listed. Anything else (assistant releases, malformed entries) is skipped silently: it never hides the
// good ones, but an answer that is not a JSON array is an error.
func ParseReleases(data []byte, includePre bool, model string) ([]Release, error) {
	out, _, err := parseReleasePage(data, includePre, model, map[string]bool{})
	sortReleases(out)
	return out, err
}
