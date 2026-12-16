package ssh

import "testing"

// A dump larger than what is kept is flagged, never returned as if it were whole (a 1.5 MiB mtd1 read as its first
// MiB made the 2K update refuse "mtd1 differs from the backup").
func TestLimitBufFlagsTruncation(t *testing.T) {
	l := &limitBuf{max: 10}
	l.Write(make([]byte, 10))
	if l.truncated() {
		t.Fatal("exactly max bytes flagged as truncated")
	}
	l.Write([]byte{1})
	if !l.truncated() || len(l.bytes()) != 10 {
		t.Fatalf("overflow not flagged (truncated %v, kept %d)", l.truncated(), len(l.bytes()))
	}
	l2 := &limitBuf{max: 4}
	l2.Write(make([]byte, 6))
	if !l2.truncated() {
		t.Fatal("one write over max not flagged")
	}
	if maxRunStdout < 5<<20 {
		t.Fatalf("maxRunStdout %d cannot hold a 5 MiB partition dump", maxRunStdout)
	}
}
