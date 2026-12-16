//go:build akamtest

package backups

// Sizes1080 returns the expected sizes of mtdblock0..7. Test builds only: package cli compares it with
// its own backup table (backups cannot import cli), so the two copies cannot drift apart.
func Sizes1080() []int64 { return append([]int64(nil), sizes1080...) }
