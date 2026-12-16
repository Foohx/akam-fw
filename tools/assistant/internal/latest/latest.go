// Package latest keeps the newest known firmware version per camera model, so the dashboard can show
// "2.3.1 → 2.4.0" without asking the network each time. One small file in the state folder
// (latest.json, 0600): the release source it came from, when it was read, and a version per model.
//
// It is only used when the user allowed the online check (internal/prefs update_check = on); the file is
// refreshed at most once a day and a failure to refresh never shows an error.
package latest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
)

// File is the name of the cache in the state folder.
const File = "latest.json"

// Every is how long a reading stays fresh.
const Every = 24 * time.Hour

// Cache is the content of the file.
type Cache struct {
	Repo     string            `json:"repo"`     // the release source the versions come from
	Checked  time.Time         `json:"checked"`  // when the last attempt was made, whatever its result
	Models   []string          `json:"models"`   // the models that attempt asked for (answered or not)
	Versions map[string]string `json:"versions"` // model id -> X.Y.Z
}

var versionRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

var modelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)

// Load reads the cache of a state folder; a missing or damaged file is an empty cache.
func Load(dir string) Cache {
	var c Cache
	b, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil || len(b) > 16<<10 || json.Unmarshal(b, &c) != nil {
		return Cache{}
	}
	clean := map[string]string{}
	for m, v := range c.Versions { // the file is not trusted: only well-formed versions of well-formed models
		if modelRe.MatchString(m) && versionRe.MatchString(v) {
			clean[m] = v
		}
	}
	c.Versions = clean
	return c
}

// Save writes the cache.
func Save(dir string, c Cache) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fsutil.AtomicWrite(filepath.Join(dir, File), b, 0o600)
}

// Fresh reports whether the last attempt for this release source was less than a day ago and asked for
// every model wanted. The attempt counts, not its result: a failure, being offline or a model with no
// release yet are not asked again before tomorrow.
func (c Cache) Fresh(now time.Time, repo string, models []string) bool {
	if c.Repo != repo || c.Checked.IsZero() || now.Sub(c.Checked) >= Every || c.Checked.After(now.Add(time.Hour)) {
		return false
	}
	tried := map[string]bool{}
	for _, m := range c.Models {
		tried[m] = true
	}
	for _, m := range models {
		if !tried[m] {
			return false
		}
	}
	return true
}

// For is the newest version known for a model, "" when none (or the source changed).
func (c Cache) For(repo, model string) string {
	if c.Repo != repo {
		return ""
	}
	return c.Versions[model]
}
