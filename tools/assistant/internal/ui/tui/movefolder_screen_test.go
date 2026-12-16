package tui

import (
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

func TestMoveFolderScreenGoldens(t *testing.T) {
	d := screens.MoveFolder{New: "~/Backups/akam", Check: "local disk, 210 GB free, writable",
		Counts: "4 cameras, 11 backups, 3.2 GB"}
	for _, tc := range []struct {
		name string
		w, h int
	}{{"screen_movefolder_80x14", 80, 14}, {"screen_movefolder_48x17", 48, 17}} {
		golden(t, tc.name, screenModel(uniTheme(), tc.w, tc.h, screenBoard(4, screens.MoveFolderScreen(d))).View())
	}
}
