package cli

import (
	"strings"
	"testing"
)

// A FIFO or a device is refused before any read: it would block the import (or never end).
func TestKeyImportRefusesANonRegularFile(t *testing.T) {
	if _, err := readKeyFile("/dev/null"); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("/dev/null accepted or wrong error: %v", err)
	}
	if _, err := readKeyFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("a directory accepted or wrong error: %v", err)
	}
}
