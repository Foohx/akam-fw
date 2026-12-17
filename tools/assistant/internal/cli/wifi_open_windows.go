//go:build windows

package cli

import "os"

// openNoFollow opens path for reading (Windows has no O_NOFOLLOW; the file is checked through its open handle).
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }
