package backups

import (
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
)

// SumLine is one line of a sha256sum / md5sum file.
type SumLine struct{ Hash, Name string }

// ParseSums reads a sha256sum / md5sum file: "<hex>  <name>" or "<hex> *<name>", blank and # lines
// ignored. Names must be plain files of the folder (no path escape, no backslash).
func ParseSums(b []byte, hexLen int) ([]SumLine, error) {
	var out []SumLine
	for i, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if len(l) < hexLen+2 || l[hexLen] != ' ' {
			return nil, fmt.Errorf("line %d is not a checksum line", i+1)
		}
		h := l[:hexLen]
		if _, err := hex.DecodeString(h); err != nil {
			return nil, fmt.Errorf("line %d is not a checksum line", i+1)
		}
		name := strings.TrimPrefix(l[hexLen+1:], " ")
		name = strings.TrimPrefix(name, "*")
		if name == "" || !filepath.IsLocal(name) || strings.Contains(name, `\`) {
			return nil, fmt.Errorf("line %d names %q, which is not a file of this folder", i+1, name)
		}
		out = append(out, SumLine{strings.ToLower(h), filepath.ToSlash(name)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("it lists no file")
	}
	return out, nil
}
