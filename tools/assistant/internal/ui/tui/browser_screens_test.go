package tui

import (
	"strings"
	"testing"

	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

func fixtureBackupList() screens.BackupList {
	return screens.BackupList{Camera: "living-room", Folder: "~/Documents/Akam backups/living-room", Total: "60 MB", Rows: []screens.BackupRow{
		{Date: "2026-11-28", Firmware: "Akam 2.3.1", Size: "16 MB", Source: "ssh", Integrity: screens.IntOK},
		{Date: "2026-11-14", Firmware: "stock", Size: "16 MB", Source: "ssh", Integrity: screens.IntOK, Note: "before install"},
		{Date: "2026-10-02", Firmware: "stock", Size: "16 MB", Source: "import", Integrity: screens.IntNoSums},
		{Date: "2026-09-30", Firmware: "unknown", Size: "12 MB", Source: "ssh", Integrity: screens.IntFailed, Bad: "mtd3.bin", Note: "incomplete"},
	}}
}

func fixturePartitions() screens.PartList {
	return screens.PartList{Camera: "living-room", Date: "2026-11-28", Integrity: screens.IntOK,
		Summary: "6 partitions · 16.0 MB · Akam 2.3.1 · taken over SSH", Rows: []screens.PartRow{
			{File: "mtd0.bin", Name: "boot", Size: "256 KB", Type: "raw", SHA: "3fa9…c1d2"},
			{File: "mtd1.bin", Name: "env", Size: "64 KB", Type: "raw", SHA: "91b0…07aa"},
			{File: "mtd2.bin", Name: "kernel", Size: "2.0 MB", Type: "raw", SHA: "c4e1…5b30"},
			{File: "mtd3.bin", Name: "appfs", Size: "9.6 MB", Type: "squashfs", SHA: "e07d…9912", Browse: true,
				Detail: "appfs  squashfs 4.0, xz, 412 files · holds Akam 2.3.1 (MANIFEST.txt)"},
			{File: "mtd4.bin", Name: "config", Size: "1.0 MB", Type: "jffs2", SHA: "5a21…ee48", Note: "export only"},
			{File: "mtd5.bin", Name: "data", Size: "3.1 MB", Type: "raw", SHA: "0b6c…41f7"},
		}}
}

func fixtureFolder() screens.Folder {
	return screens.Folder{Path: []string{"…", "2026-11-28", "appfs", "/etc"}, Count: "7 items · read-only", Rows: []screens.EntryRow{
		{Name: "../", Up: true},
		{Name: "akam/", Size: "-", Mode: "drwxr-xr-x"},
		{Name: "init.d/", Size: "-", Mode: "drwxr-xr-x"},
		{Name: "MANIFEST.txt", Size: "212 B", Mode: "-rw-r--r--"},
		{Name: "passwd", Size: "412 B", Mode: "-rw-r--r--"},
		{Name: "resolv.conf", Size: "link", Mode: "→ /tmp/resolv.conf"},
		{Name: "wpa_supplicant.conf", Size: "188 B", Mode: "-rw-------", Warn: "! has secrets"},
	}}
}

func fixtureViewer() screens.Viewer {
	return screens.Viewer{Path: []string{"…", "/etc", "wpa_supplicant.conf"}, Facts: "188 B · text", Hidden: true, Lines: []string{
		"ctrl_interface=/var/run/wpa_supplicant", "update_config=0", "", "network={", `    ssid="home-wifi"`,
		"    psk=••••••••••••", "    key_mgmt=WPA-PSK", "}"}}
}

func TestBrowserScreenGoldens(t *testing.T) {
	th := uniTheme()
	for _, tc := range []struct {
		name string
		b    ui.Board
		w, h int
	}{
		{"screen_backups_80x11", screenBoard(4, screens.BackupListScreen(fixtureBackupList())), 80, 11},
		{"screen_backups_48x11", screenBoard(4, screens.BackupListScreen(fixtureBackupList())), 48, 11},
		{"screen_partitions_80x15", screenBoard(6, screens.PartListScreen(fixturePartitions())), 80, 15},
		{"screen_partitions_48x15", screenBoard(6, screens.PartListScreen(fixturePartitions())), 48, 15},
		{"screen_folder_80x12", screenBoard(7, screens.FolderScreen(fixtureFolder())), 80, 12},
		{"screen_folder_48x12", screenBoard(7, screens.FolderScreen(fixtureFolder())), 48, 12},
		{"screen_viewer_80x12", screenBoard(8, screens.ViewerScreen(fixtureViewer())), 80, 12},
		{"screen_viewer_48x12", screenBoard(8, screens.ViewerScreen(fixtureViewer())), 48, 12},
	} {
		m := screenModel(th, tc.w, tc.h, tc.b)
		if strings.Contains(tc.name, "partitions") {
			press(m, "down", "down", "down") // the appfs row, with its detail line
		}
		if strings.Contains(tc.name, "folder") {
			press(m, "down", "down", "down", "down", "down", "down")
		}
		golden(t, tc.name, m.View())
	}
}

// The viewer's cursor is its scroll position: the first line shown follows it.
func TestViewerScrolls(t *testing.T) {
	m := screenModel(uniTheme(), 80, 12, screenBoard(8, screens.ViewerScreen(fixtureViewer())))
	press(m, "down", "down", "down")
	v := m.View()
	if strings.Contains(v, "ctrl_interface") || !strings.Contains(v, "4  network={") {
		t.Errorf("scroll:\n%s", v)
	}
}

// The unknown firmware of a backup is dimmed text, an error carries its glyph and the word ERROR.
func TestBackupListErrorIsNotColourOnly(t *testing.T) {
	v := screenModel(uniTheme(), 80, 11, screenBoard(4, screens.BackupListScreen(fixtureBackupList()))).View()
	if !strings.Contains(v, "✗ ERROR mtd3.bin") || !strings.Contains(v, "! no checksums") {
		t.Errorf("states:\n%s", v)
	}
}
