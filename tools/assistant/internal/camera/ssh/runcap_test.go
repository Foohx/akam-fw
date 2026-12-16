package ssh_test

import (
	"context"
	"testing"

	camssh "github.com/Foohx/akam-fw/tools/assistant/internal/camera/ssh"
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
