package backups

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Foohx/akam-fw/tools/assistant/internal/fsutil"
	"github.com/Foohx/akam-fw/tools/assistant/internal/squashfs"
)

// Browsing the squashfs partitions of a backup: folders, files, a text or hex view with the secrets
// hidden, and extraction. The image is untrusted: the squashfs reader enforces its limits, the view and
// the extraction add their own, and nothing is ever written inside the backup folder.

const (
	maxImage     = 16 << 20 // largest squashfs partition opened
	maxViewBytes = 1 << 20  // largest file shown whole
	maxViewLines = 5000
	hexBytes     = 256
	maxListed    = 5000     // entries of one folder shown
	secretScan   = 32 << 10 // largest file read to flag its secrets in a listing
	maxExtract   = 256 << 20
	maxExtractN  = 20000
)

// Squash is an open squashfs partition.
type Squash struct {
	fs *squashfs.FS
	f  *os.File
}

// OpenSquash opens a squashfs partition file of a backup, read only.
func OpenSquash(dir string, p Partition) (*Squash, error) {
	if p.Type != "squashfs" {
		return nil, fmt.Errorf("%s is %s, not squashfs", p.File, p.Type)
	}
	f, err := openRegular(filepath.Join(dir, p.File))
	if err != nil {
		return nil, err
	}
	lim := squashfs.DefaultLimits()
	lim.MaxImageSize = maxImage
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	fsys, err := squashfs.OpenLimits(f, fi.Size(), lim)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &Squash{fs: fsys, f: f}, nil
}

// Close releases the file.
func (s *Squash) Close() { _ = s.f.Close() }

// Entry is one line of a folder.
type Entry struct {
	Name    string
	Path    string
	Dir     bool
	Link    bool
	Special bool // device, fifo, socket
	Size    int64
	Mode    string // drwxr-xr-x
	Target  string // of a link
	Secrets bool   // a small text file with a value that would be hidden
}

func modeString(t squashfs.FileType, m uint16) string {
	b := []byte("----------")
	b[0] = t.Letter()[0]
	if t == squashfs.TypeFile {
		b[0] = '-'
	}
	const rwx = "rwxrwxrwx"
	for i := 0; i < 9; i++ {
		if m&(1<<uint(8-i)) != 0 {
			b[1+i] = rwx[i]
		}
	}
	if m&0o4000 != 0 {
		b[3] = map[byte]byte{'x': 's', '-': 'S'}[b[3]]
	}
	if m&0o1000 != 0 {
		b[9] = map[byte]byte{'x': 't', '-': 'T'}[b[9]]
	}
	return string(b)
}

// List returns the entries of a folder: folders first, then files, by name. The first entry is not "..":
// the caller adds it.
func (s *Squash) List(dir string) ([]Entry, error) {
	infos, err := s.fs.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(infos) > maxListed {
		infos = infos[:maxListed]
	}
	var out []Entry
	for _, fi := range infos {
		e := Entry{Name: fi.Name, Path: fi.Path, Mode: modeString(fi.Type, fi.Mode), Size: fi.Size}
		switch fi.Type {
		case squashfs.TypeDir:
			e.Dir, e.Size = true, -1
		case squashfs.TypeSymlink:
			e.Link, e.Target = true, fi.Target
		case squashfs.TypeFile:
			if fi.Size > 0 && fi.Size <= secretScan {
				if b, err := s.fs.ReadFile(fi.Path); err == nil && isText(b) {
					e.Secrets = HasSecrets(fi.Path, string(b))
				}
			}
		default:
			e.Special = true
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Files counts the regular files of the image (bounded by the reader's limits).
func (s *Squash) Files() int {
	n := 0
	_ = s.fs.Walk("/", func(fi squashfs.FileInfo) error {
		if fi.Type == squashfs.TypeFile {
			n++
		}
		return nil
	})
	return n
}

// Info says "squashfs 4.0, xz".
func (s *Squash) Info() string {
	i := s.fs.Info()
	return "squashfs 4.0, " + i.CompressionName()
}

// Version is the Akam version recorded in MANIFEST.txt of the image ("" when there is none).
func (s *Squash) Version() string {
	for _, p := range []string{"/local/akam/MANIFEST.txt", "/usr/local/akam/MANIFEST.txt", "/MANIFEST.txt"} {
		b, err := s.fs.ReadFile(p)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "akam_version="); ok {
				return clean(v)
			}
		}
		return ""
	}
	return ""
}

func isText(b []byte) bool {
	n := min(len(b), 8192)
	return utf8.Valid(b[:n]) && !strings.ContainsRune(string(b[:n]), 0)
}

// View is what the viewer shows of a file.
type View struct {
	Text      bool
	Lines     []string // text, secrets hidden unless asked; or the hex dump of the first bytes
	Size      int64
	Hidden    int  // lines whose secret was hidden
	Truncated bool // only the first part is shown
}

// ViewFile reads a file for the viewer. Text is cut to 1 MiB / 5000 lines, control characters are
// replaced; a binary file gives the type and a hex dump of its first 256 bytes. reveal shows the secrets.
func (s *Squash) ViewFile(p string, reveal bool) (View, error) {
	fi, err := s.fs.Lstat(p)
	if err != nil {
		return View{}, err
	}
	if fi.Type != squashfs.TypeFile {
		return View{}, fmt.Errorf("%s is not a regular file", p)
	}
	r, err := s.fs.OpenFile(p)
	if err != nil {
		return View{}, err
	}
	b, err := io.ReadAll(io.LimitReader(r, maxViewBytes))
	if err != nil {
		return View{}, err
	}
	v := View{Size: fi.Size, Truncated: fi.Size > int64(len(b))}
	if !isText(b) {
		v.Lines = hexDump(b[:min(len(b), hexBytes)])
		v.Truncated = fi.Size > hexBytes
		return v, nil
	}
	v.Text = true
	for i, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if i >= maxViewLines {
			v.Truncated = true
			break
		}
		l = strings.TrimRight(l, "\r")
		if !reveal {
			var hid bool
			if l, hid = MaskLine(p, l); hid {
				v.Hidden++
			}
		}
		v.Lines = append(v.Lines, visible(l))
	}
	return v, nil
}

// visible replaces control characters (a file of the camera must not drive the terminal) and tabs.
func visible(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			sb.WriteString("    ")
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			sb.WriteRune('·')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func hexDump(b []byte) []string {
	var out []string
	for i := 0; i < len(b); i += 16 {
		end := min(i+16, len(b))
		var hx, asc strings.Builder
		for j := i; j < i+16; j++ {
			if j < end {
				fmt.Fprintf(&hx, "%02x ", b[j])
				if b[j] >= 0x20 && b[j] < 0x7f {
					asc.WriteByte(b[j])
				} else {
					asc.WriteByte('.')
				}
			} else {
				hx.WriteString("   ")
			}
		}
		out = append(out, fmt.Sprintf("%04x  %s %s", i, hx.String(), asc.String()))
	}
	return out
}

// safeName is a file name that can be created on every system.
func safeName(n string) bool {
	return n != "" && n != "." && n != ".." && filepath.IsLocal(n) && !strings.ContainsAny(n, `/\:*?"<>|`) &&
		!fsutil.ReservedName(n) && !strings.HasSuffix(n, ".") && !strings.HasSuffix(n, " ") && utf8.ValidString(n)
}

// createNew creates dir/name for writing and never replaces anything: a taken name gets -2, -3...
func createNew(dir, name string) (*os.File, string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, n), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return f, filepath.Join(dir, n), nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("too many files with that name")
}

// Extract copies a file or a folder of the image into dest (an existing folder) and returns what it
// created. Names are checked (no .., no separators, no Windows device names), nothing is replaced,
// links and devices are skipped, and the total is capped. Files are made private (0600).
func (s *Squash) Extract(p, dest string) (string, int, error) {
	fi, err := s.fs.Lstat(p)
	if err != nil {
		return "", 0, err
	}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		return "", 0, fmt.Errorf("%s is not a folder", dest)
	}
	name := path.Base(fi.Path)
	if fi.Path == "/" {
		name = "image"
	}
	if !safeName(name) {
		return "", 0, fmt.Errorf("the name %q cannot be created on this computer", name)
	}
	var total int64
	var count int
	var first string
	var copyTree func(src, dst string) error
	copyTree = func(src, dst string) error {
		info, err := s.fs.Lstat(src)
		if err != nil {
			return err
		}
		switch info.Type {
		case squashfs.TypeDir:
			kids, err := s.fs.ReadDir(src)
			if err != nil {
				return err
			}
			made := dst
			for i := 1; ; i++ {
				if err := os.Mkdir(made, 0o700); err == nil {
					break
				} else if !errors.Is(err, os.ErrExist) || i > 999 {
					return err
				}
				made = fmt.Sprintf("%s-%d", dst, i+1)
			}
			if first == "" {
				first = made
			}
			for _, k := range kids {
				if !safeName(k.Name) {
					continue
				}
				if err := copyTree(k.Path, filepath.Join(made, k.Name)); err != nil {
					return err
				}
			}
		case squashfs.TypeFile:
			if count++; count > maxExtractN {
				return errors.New("too many files")
			}
			if total += info.Size; total > maxExtract {
				return errors.New("more than 256 MiB: extract a smaller folder")
			}
			r, err := s.fs.OpenFile(src)
			if err != nil {
				return err
			}
			f, out, err := createNew(filepath.Dir(dst), filepath.Base(dst))
			if err != nil {
				return err
			}
			if first == "" {
				first = out
			}
			_, cerr := io.Copy(f, r)
			if e := f.Close(); cerr == nil {
				cerr = e
			}
			if cerr != nil {
				_ = os.Remove(out)
				return cerr
			}
		}
		return nil
	}
	if err := copyTree(fi.Path, filepath.Join(dest, name)); err != nil {
		return first, count, err
	}
	return first, count, nil
}

// ExportPartition copies a partition file of a backup to dest (an existing folder), never replacing a
// file, and returns the new path.
func ExportPartition(b Backup, p Partition, dest string) (string, error) {
	if !p.Present {
		return "", fmt.Errorf("%s is missing from the backup", p.File)
	}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dest)
	}
	src, err := openRegular(filepath.Join(b.Dir, p.File))
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, out, err := createNew(dest, p.File)
	if err != nil {
		return "", err
	}
	_, cerr := io.Copy(f, src)
	if e := f.Close(); cerr == nil {
		cerr = e
	}
	if cerr != nil {
		_ = os.Remove(out)
		return "", cerr
	}
	return out, nil
}

// AppPartition is the partition that holds the APP (the firmware the camera runs): mtdblock7 on the
// 1080p, mtd3 on the 2K.
func (b Backup) AppPartition() (Partition, bool) {
	i := map[Layout]int{Layout1080: 7, Layout2K: 3}[b.Layout]
	if b.Layout == LayoutNone || i >= len(b.Partitions) || !b.Partitions[i].Present {
		return Partition{}, false
	}
	return b.Partitions[i], true
}

// Firmware says what the backup holds: "Akam 2.3.1" (read from the APP's manifest), "Akam", "stock" (an
// APP without the Akam manifest) or "unknown".
func (b Backup) Firmware() string {
	p, ok := b.AppPartition()
	if !ok || p.Type != "squashfs" {
		if b.FromAkam() {
			return "Akam"
		}
		return "unknown"
	}
	s, err := OpenSquash(b.Dir, p)
	if err != nil {
		return "unknown"
	}
	defer s.Close()
	if v := s.Version(); v != "" {
		return "Akam " + v
	}
	if b.FromAkam() {
		return "Akam"
	}
	return "stock"
}
