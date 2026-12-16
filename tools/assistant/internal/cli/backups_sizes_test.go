package cli

import (
	"slices"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backups"
)

// internal/backups keeps its own copy of the 1080p partition sizes (it cannot import cli).
func TestBackupsSizesMatchTheBackupFlow(t *testing.T) {
	if !slices.Equal(backups.Sizes1080(), camMtdSizes) {
		t.Errorf("backups.Sizes1080 = %v, cli camMtdSizes = %v", backups.Sizes1080(), camMtdSizes)
	}
}
