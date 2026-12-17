package ssh_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
	"github.com/Foohx/akam-fw/tools/assistant/internal/testfake"
)

// A whole partition dump comes back whole: partition 7 of the fake camera is 5 MiB (the size of the 1080p APP, larger
// than the 2K appfs). The memory bound itself (maxRunStdout, an overflow is ErrStdoutTruncated, never a silently
// shortened answer) is tested on limitBuf in limitbuf_test.go.
func TestRunReturnsAWholePartitionDump(t *testing.T) {
	f := newFixture(t)
	c, err := camssh.Dial(f.cfg(yes))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.Run(context.Background(), readCmd, nil)
	if err != nil || res.Status != 0 {
		t.Fatalf("%+v %v", res.Status, err)
	}
	if len(res.Stdout) != 5<<20 {
		t.Errorf("kept %d bytes, want the whole %d", len(res.Stdout), 5<<20)
	}
}

// End to end (SSH session of the fixture): a command printing more than the limit makes Run return ErrStdoutTruncated
// with exactly maxRunStdout bytes kept, never a shortened answer taken as whole; a command printing exactly the limit
// is complete. A later reorder of the check in Run (status or error before the truncation flag) fails here.
func TestRunOverTheStdoutLimitIsTruncated(t *testing.T) {
	for _, tc := range []struct {
		name      string
		extra     int
		truncated bool
	}{
		{"one byte over", 1, true},
		{"far over", 3 << 20, true},
		{"exactly the limit", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size := camssh.MaxRunStdout + tc.extra
			f := newFixtureWith(t, testfake.Options{MtdRead: func(n, read int, data []byte) ([]byte, bool) {
				return bytes.Repeat([]byte{0xA5}, size), false
			}})
			c, err := camssh.Dial(f.cfg(yes))
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			res, err := c.Run(context.Background(), readCmd, nil)
			if tc.truncated {
				if !errors.Is(err, camssh.ErrStdoutTruncated) {
					t.Fatalf("err = %v, want ErrStdoutTruncated", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if len(res.Stdout) != camssh.MaxRunStdout {
				t.Errorf("kept %d bytes, want exactly %d", len(res.Stdout), camssh.MaxRunStdout)
			}
		})
	}
}
