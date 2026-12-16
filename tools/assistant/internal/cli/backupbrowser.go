package cli

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backuploc"
	"github.com/Foohx/akam-fw/tools/assistant/internal/backups"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui"
	"github.com/Foohx/akam-fw/tools/assistant/internal/ui/screens"
)

// The backup browser (screens 4, 5, 6a and 6b): the backups of a camera, their partitions, the files of
// a squashfs partition and a file viewer. It only reads the backup folder: the only things it writes
// are what the user asks to export or extract (a folder of their choice, never replacing a file) and a
// deletion confirmed by typing.

// sizeText is "212 B", "256 KB", "9.6 MB", "16 MB".
func sizeText(n int64) string {
	switch {
	case n < 0:
		return "-"
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	case n < 10<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n < 1<<30:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func shortSum(s string) string {
	if len(s) < 12 {
		return ""
	}
	return s[:4] + "…" + s[len(s)-4:]
}

// bkItem is one backup of the list with what the background check found.
type bkItem struct {
	root string // the backup folder it was found in
	b    backups.Backup
	fw   string
	done bool
}

func (it *bkItem) bad() string {
	if len(it.b.Problems) == 0 {
		return ""
	}
	f, _, _ := strings.Cut(it.b.Problems[0], ":")
	return f
}

func (it *bkItem) integrity() screens.Integrity {
	if !it.done {
		return screens.IntPending
	}
	switch it.b.Integrity {
	case backups.OK:
		return screens.IntOK
	case backups.NoSums:
		return screens.IntNoSums
	}
	return screens.IntFailed
}

// boardAction runs an action on a clean panel (the board is hidden meanwhile) and shows its error screen.
func (a *App) boardAction(bd ui.Boarder, label string, fn func() error) {
	bd.CloseBoard()
	a.clearOutput()
	a.runScreen(label, fn)
}

// askFolder asks where to write and returns an existing folder ("" when cancelled).
func (a *App) askFolder(what string) (string, error) {
	def, _ := os.UserHomeDir()
	for {
		d, err := a.UI.Prompt("  Folder to "+what+" (empty: cancel):", def)
		if err != nil || strings.TrimSpace(d) == "" {
			return "", err
		}
		d = strings.TrimSpace(d)
		if strings.HasPrefix(d, "~") {
			if h, e := os.UserHomeDir(); e == nil {
				d = filepath.Join(h, strings.TrimPrefix(d, "~"))
			}
		}
		if hasControl(d) {
			a.UI.Say("  That is not a usable path.")
			continue
		}
		if st, e := os.Stat(d); e != nil || !st.IsDir() {
			a.UI.Say("  " + ui.Sanitize(d) + " is not an existing folder; create it first.")
			def = ""
			continue
		}
		if insideBackupRoots(d, append([]string{a.backupScanRoot()}, a.oldBackupRoots()...)) {
			a.UI.Say("  Choose a folder outside the backup folders: backups are never modified.")
			def = ""
			continue
		}
		return d, nil
	}
}

// insideBackupRoots reports whether the folder d is, or is below, one of the backup folders (empty names
// are skipped). d is compared with its links resolved (or those of its nearest existing parent), so a link
// to a backup folder does not get a write into a backup.
func insideBackupRoots(d string, roots []string) bool {
	real := d
	for p := d; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			real = filepath.Join(r, strings.TrimPrefix(d, p))
			break
		}
		up := filepath.Dir(p)
		if up == p {
			break
		}
		p = up
	}
	for _, r := range roots {
		if r != "" && (inside(r, d) || inside(r, real)) {
			return true
		}
	}
	return false
}

// backupBrowser is screen 4 for one camera; Esc returns.
func (a *App) backupBrowser(bd ui.Boarder, cam string) {
	root := a.backupScanRoot()
	if root == "" {
		return
	}
	var mu sync.Mutex
	var items []*bkItem
	load := func() {
		old := map[string]*bkItem{}
		mu.Lock()
		for _, it := range items {
			old[it.b.Dir] = it
		}
		mu.Unlock()
		var next []*bkItem
		for _, r := range append([]string{root}, a.oldBackupRoots()...) {
			for _, b := range backups.Scan(r, cam) {
				if o, ok := old[b.Dir]; ok && o.done {
					next = append(next, o)
					continue
				}
				next = append(next, &bkItem{b: b, root: r})
			}
		}
		sort.SliceStable(next, func(i, j int) bool { return next[i].b.Date.After(next[j].b.Date) })
		mu.Lock()
		items = next
		mu.Unlock()
	}
	folder := tilde(filepath.Join(backups.Top(root), backuploc.CameraDir(cam)))
	filter := ""
	// visible is the backups that match the filter word (date, firmware, source, state), caller holds mu
	visible := func() []*bkItem {
		if filter == "" {
			return items
		}
		var out []*bkItem
		w := strings.ToLower(filter)
		for _, it := range items {
			hay := strings.ToLower(strings.Join([]string{it.b.Date.Format("2006-01-02"), it.fw, it.b.Source, string(it.b.Integrity), it.b.Kind}, " "))
			if strings.Contains(hay, w) {
				out = append(out, it)
			}
		}
		return out
	}
	show := func() {
		mu.Lock()
		defer mu.Unlock()
		d := screens.BackupList{Camera: ui.Sanitize(cam), Folder: folder, Filter: filter}
		var total int64
		bd2 := ui.Board{Keys: []ui.BoardKey{{Key: "n"}, {Key: "v"}, {Key: "D"}, {Key: "/"}},
			Help: []string{"Enter opens a backup, n makes a new one, v reads it again and checks its SHA256SUMS, D (capital) deletes it after you type delete, / shows only the backups that match a word.",
				"The backup folder is read-only here: nothing in it is ever modified."}}
		for _, it := range visible() {
			total += it.b.Size
			fw := it.fw
			if !it.done {
				fw = "…"
			}
			src := it.b.Source
			if src == "" {
				src = "-"
			}
			note := ""
			if it.done && it.b.Integrity == backups.Incomplete {
				note = "incomplete"
			} else if it.done && it.b.Integrity == backups.Failed {
				note = "differs"
			} else if it.root != root {
				note = "old folder"
			}
			d.Rows = append(d.Rows, screens.BackupRow{Date: it.b.Date.Format("2006-01-02"), Firmware: fw, Size: sizeText(it.b.Size),
				Source: src, Integrity: it.integrity(), Bad: it.bad(), Note: note})
			bd2.Rows = append(bd2.Rows, ui.BoardRow{ID: it.b.Dir, Label: it.b.Dir})
		}
		d.Total = sizeText(total)
		bd2.Frame = screens.BackupListScreen(d)
		bd.SetBoard(bd2)
	}
	check := func(ctx context.Context, only *bkItem) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			mu.Lock()
			todo := append([]*bkItem(nil), items...)
			mu.Unlock()
			for _, it := range todo {
				if only != nil && it != only || (only == nil && it.done) {
					continue
				}
				b := it.b
				if err := backups.Verify(ctx, &b); err != nil {
					return
				}
				fw := b.Firmware()
				mu.Lock()
				it.b, it.fw, it.done = b, fw, true
				mu.Unlock()
				show()
			}
		}()
		return done
	}
	load()
	for {
		show()
		ctx, cancel := context.WithCancel(a.ctxOrBackground())
		done := check(ctx, nil)
		key, row, err := bd.BoardKey()
		cancel()
		<-done
		if err != nil || key == "esc" {
			return
		}
		mu.Lock()
		var it *bkItem
		if vs := visible(); row >= 0 && row < len(vs) {
			it = vs[row]
		}
		mu.Unlock()
		switch key {
		case "/":
			a.boardAction(bd, "Filter", func() error {
				v, err := a.UI.Prompt("  Show only the backups that contain (a date, ssh, import, stock, ok...; empty: all):", "")
				if err == nil {
					mu.Lock()
					filter = strings.TrimSpace(v)
					mu.Unlock()
				}
				return nil
			})
		case "enter":
			if it != nil {
				a.partitionBrowser(bd, cam, it)
			}
		case "n":
			a.cameraAction(bd, cam, "backup")
			load()
		case "v":
			if it != nil {
				mu.Lock()
				it.done = false
				mu.Unlock()
				show()
				ctx, cancel := context.WithCancel(a.ctxOrBackground())
				<-check(ctx, it)
				cancel()
			}
		case "D":
			if it != nil {
				a.boardAction(bd, "Delete a backup", func() error { return a.deleteBackup(it.root, cam, it.b) })
				load()
			}
		}
	}
}

func (a *App) ctxOrBackground() context.Context {
	if a.Ctx != nil {
		return a.Ctx
	}
	return context.Background()
}

// deleteBackup removes one backup folder after the user typed "delete". The folder must be a backup of
// this camera inside the backup folder (no link, nothing above it).
func (a *App) deleteBackup(root, cam string, b backups.Backup) error {
	camDir := filepath.Join(backups.Top(root), backuploc.CameraDir(cam))
	rel, err := filepath.Rel(camDir, b.Dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
		return a.UI.Fail("that folder is not a backup of "+ui.Sanitize(cam)+" in the backup folder.", "nothing was deleted.")
	}
	if fi, err := os.Lstat(b.Dir); err != nil || !fi.IsDir() {
		return a.UI.Fail("that backup is not a plain folder.", "nothing was deleted.")
	}
	a.UI.Say("  This deletes " + ui.Sanitize(tilde(b.Dir)) + " (" + sizeText(b.Size) + "). It cannot be undone.")
	ans, err := a.UI.Prompt("  Type delete to confirm (empty: cancel):", "")
	if err != nil || strings.TrimSpace(ans) != "delete" {
		a.UI.Say("  Nothing was deleted.")
		return nil
	}
	if err := os.RemoveAll(b.Dir); err != nil {
		return a.UI.Fail("cannot delete the backup: "+err.Error(), "close what uses the folder and try again.")
	}
	a.Log.Line("DELETE backup %s of %s", filepath.Base(b.Dir), cam)
	a.UI.Good("  Backup " + filepath.Base(b.Dir) + " deleted.")
	return nil
}

// partitionBrowser is screen 5.
func (a *App) partitionBrowser(bd ui.Boarder, cam string, it *bkItem) {
	date := it.b.Date.Format("2006-01-02")
	for {
		b := it.b
		detail := map[int]string{}
		d := screens.PartList{Camera: ui.Sanitize(cam), Date: date, Integrity: screens.IntPending}
		if it.done {
			d.Integrity = it.integrity()
			d.Bad = it.bad()
		}
		how := "taken over SSH"
		if b.Source == "import" {
			how = "imported"
		}
		d.Summary = fmt.Sprintf("%d partitions %s %.1f MB %s %s %s %s", len(b.Partitions), "·", float64(b.Size)/(1<<20), "·", it.fw, "·", how)
		board := ui.Board{Keys: []ui.BoardKey{{Key: "e"}, {Key: "v"}, {Key: "R"}},
			Help: []string{"Enter opens a squashfs partition like a folder, e copies a partition file to a folder you choose, v checks the checksums again, R shows how to restore."}}
		for i, p := range b.Partitions {
			row := screens.PartRow{File: p.File, Name: p.Name, Size: sizeText(p.Size), Type: p.Type, SHA: shortSum(p.SHA256)}
			switch {
			case !p.Present:
				row.Size, row.Type, row.Note = "-", "", "missing"
			case p.Type == "squashfs":
				row.Browse = true
				if s, err := backups.OpenSquash(b.Dir, p); err == nil {
					txt := fmt.Sprintf("%s  %s, %d files", orStr(p.Name, p.File), s.Info(), s.Files())
					if v := s.Version(); v != "" {
						txt += " · holds Akam " + v + " (MANIFEST.txt)"
					}
					detail[i] = txt
					s.Close()
				}
			default:
				row.Note = "export only"
			}
			row.Detail = detail[i]
			d.Rows = append(d.Rows, row)
			board.Rows = append(board.Rows, ui.BoardRow{ID: p.File, Label: p.File})
		}
		board.Frame = screens.PartListScreen(d)
		bd.SetBoard(board)
		key, row, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		if row < 0 || row >= len(b.Partitions) {
			continue
		}
		p := b.Partitions[row]
		switch key {
		case "enter":
			if p.Present && p.Type == "squashfs" {
				a.folderBrowser(bd, cam, date, b, p)
			}
		case "e":
			a.boardAction(bd, "Export a partition", func() error {
				dest, err := a.askFolder("export " + p.File + " to")
				if err != nil || dest == "" {
					return nil
				}
				out, err := backups.ExportPartition(b, p, dest)
				if err != nil {
					return a.UI.Fail("cannot export "+p.File+": "+err.Error(), "choose another folder.")
				}
				a.UI.Good("  Exported " + p.File + " to " + ui.Sanitize(tilde(out)) + ".")
				return nil
			})
		case "v":
			ctx, cancel := context.WithCancel(a.ctxOrBackground())
			nb := it.b
			if backups.Verify(ctx, &nb) == nil {
				it.b, it.done = nb, true
			}
			cancel()
		case "R":
			a.cameraAction(bd, cam, "backup")
		}
	}
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// folderBrowser is screen 6a: a squashfs partition as folders; Esc goes up, then back to the partitions.
func (a *App) folderBrowser(bd ui.Boarder, cam, date string, b backups.Backup, p backups.Partition) {
	s, err := backups.OpenSquash(b.Dir, p)
	if err != nil {
		a.boardAction(bd, "Browse "+p.File, func() error {
			return a.UI.Fail("cannot read "+p.File+" as a squashfs image: "+err.Error(), "export the partition instead (e).")
		})
		return
	}
	defer s.Close()
	dir := "/"
	for {
		es, err := s.List(dir)
		if err != nil {
			a.boardAction(bd, "Browse "+p.File, func() error { return a.UI.Fail("cannot list "+ui.Sanitize(dir)+": "+err.Error(), "go back with Esc.") })
			return
		}
		f := screens.Folder{Path: []string{date, orStr(p.Name, p.File), dir}, Count: fmt.Sprintf("%d items · read-only", len(es))}
		board := ui.Board{Keys: []ui.BoardKey{{Key: "x"}},
			Help: []string{"Enter opens a folder or a file, x extracts the line under the cursor to a folder you choose (nothing is replaced), Esc goes up.",
				"Files that hold secrets are flagged; the viewer hides their values."}}
		var shown []backups.Entry
		if dir != "/" {
			f.Rows = append(f.Rows, screens.EntryRow{Name: "../", Up: true})
			board.Rows = append(board.Rows, ui.BoardRow{ID: ".."})
			shown = append(shown, backups.Entry{})
		}
		for _, e := range es {
			r := screens.EntryRow{Name: e.Name, Mode: e.Mode, Size: sizeText(e.Size)}
			switch {
			case e.Dir:
				r.Name, r.Size = e.Name+"/", "-"
			case e.Link:
				r.Size, r.Mode = "link", "→ "+e.Target
			case e.Special:
				r.Size = "-"
			case e.Secrets:
				r.Warn = "! has secrets"
			}
			f.Rows = append(f.Rows, r)
			board.Rows = append(board.Rows, ui.BoardRow{ID: e.Path})
			shown = append(shown, e)
		}
		board.Frame = screens.FolderScreen(f)
		bd.SetBoard(board)
		key, row, err := bd.BoardKey()
		if err != nil {
			return
		}
		if key == "esc" {
			if dir == "/" {
				return
			}
			dir = path.Dir(dir)
			continue
		}
		if row < 0 || row >= len(shown) {
			continue
		}
		e := shown[row]
		isUp := dir != "/" && row == 0
		switch key {
		case "enter":
			switch {
			case isUp:
				dir = path.Dir(dir)
			case e.Dir:
				dir = e.Path
			case !e.Link && !e.Special:
				a.fileViewer(bd, date, orStr(p.Name, p.File), s, e)
			}
		case "x":
			if isUp {
				continue
			}
			a.boardAction(bd, "Extract", func() error {
				dest, err := a.askFolder("extract " + e.Name + " to")
				if err != nil || dest == "" {
					return nil
				}
				out, n, err := s.Extract(e.Path, dest)
				if err != nil {
					return a.UI.Fail("cannot extract "+ui.Sanitize(e.Name)+": "+err.Error(), "choose another folder or a smaller part.")
				}
				a.UI.Good(fmt.Sprintf("  Extracted %d file(s) to %s (links and devices are skipped).", n, ui.Sanitize(tilde(out))))
				return nil
			})
		}
	}
}

// fileViewer is screen 6b. The secrets stay hidden until the user types "show"; what is shown is never
// written to the log.
func (a *App) fileViewer(bd ui.Boarder, date, part string, s *backups.Squash, e backups.Entry) {
	reveal := false
	for {
		v, err := s.ViewFile(e.Path, reveal)
		if err != nil {
			a.boardAction(bd, "View", func() error { return a.UI.Fail("cannot read "+ui.Sanitize(e.Name)+": "+err.Error(), "") })
			return
		}
		kind := "binary"
		if v.Text {
			kind = "text"
		}
		cut := ""
		if v.Truncated {
			cut = map[bool]string{true: "first 5000 lines", false: "first 256 bytes"}[v.Text]
		}
		d := screens.Viewer{Path: []string{date, part, path.Dir(e.Path), e.Name}, Facts: sizeText(int64(v.Size)) + " · " + kind,
			Hidden: v.Hidden > 0, Lines: v.Lines, Cut: cut}
		board := ui.Board{Keys: []ui.BoardKey{{Key: "x"}, {Key: "!"}},
			Help: []string{"Up and down scroll. x extracts this file to a folder you choose. ! shows the hidden secrets after you type show; they are never written to the log."}}
		for i := range v.Lines {
			board.Rows = append(board.Rows, ui.BoardRow{ID: fmt.Sprint(i)})
		}
		board.Frame = screens.ViewerScreen(d)
		bd.SetBoard(board)
		key, _, err := bd.BoardKey()
		if err != nil || key == "esc" {
			return
		}
		switch key {
		case "x":
			a.boardAction(bd, "Extract", func() error {
				dest, err := a.askFolder("extract " + e.Name + " to")
				if err != nil || dest == "" {
					return nil
				}
				out, _, err := s.Extract(e.Path, dest)
				if err != nil {
					return a.UI.Fail("cannot extract "+ui.Sanitize(e.Name)+": "+err.Error(), "choose another folder.")
				}
				a.UI.Good("  Extracted to " + ui.Sanitize(tilde(out)) + ".")
				return nil
			})
		case "!":
			if v.Hidden == 0 || reveal {
				continue
			}
			a.boardAction(bd, "Show secrets", func() error {
				a.UI.Say("  The values of passwords and keys will be shown on this screen only.")
				ans, err := a.UI.Prompt("  Type show to display them (empty: cancel):", "")
				if err == nil && strings.TrimSpace(ans) == "show" {
					reveal = true
				}
				return nil
			})
		}
	}
}
