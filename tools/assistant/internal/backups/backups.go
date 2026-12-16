// Package backups indexes the backups of the cameras found in the backup folder: one folder per
// backup (<root>/Akam backups/<camera>/<YYYYMMDD>[-N]) holding the flash partitions, SHA256SUMS,
// README.txt and camera_info.txt. It only reads: nothing is ever written in a backup folder.
package backups

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backuploc"
	"github.com/Foohx/akam-fw/tools/assistant/internal/installer/appfs"
)

// Layout is the set of partition files a backup holds, which tells the camera family.
type Layout string

const (
	Layout1080 Layout = "1080p" // mtdblock0..7.bin
	Layout2K   Layout = "2K"    // mtd0..5.bin
	LayoutNone Layout = ""      // a mix of both
)

// Integrity is what the checks say about a backup.
type Integrity string

const (
	Unchecked  Integrity = "unchecked"  // Scan does not read the partitions
	OK         Integrity = "ok"         // SHA256SUMS lists and matches every partition
	NoSums     Integrity = "no-sums"    // no SHA256SUMS: nothing to check against
	Failed     Integrity = "failed"     // a partition differs from SHA256SUMS, or SHA256SUMS is unreadable
	Incomplete Integrity = "incomplete" // a partition is missing, has the wrong size, or is not in SHA256SUMS
)

// Limits: a hostile or huge folder cannot make a scan unbounded.
const (
	maxPerCamera = 500
	maxCameras   = 200
	maxInfoBytes = 16 << 10
	maxSumsBytes = 64 << 10
)

// Partition is one partition file of a backup.
type Partition struct {
	File    string // mtd3.bin
	Name    string // appfs, "" when not known
	Size    int64  // bytes found, -1 when the file is missing
	Want    int64  // bytes expected
	Type    string // squashfs, jffs2, uimage, dtb, gzip, xz, empty, raw ("" when missing)
	SHA256  string // filled by Verify
	Present bool
}

// Backup is one backup folder.
type Backup struct {
	Camera     string // the camera folder name
	Dir        string
	Date       time.Time // from the folder name, else the folder's modification time
	Layout     Layout
	Model      string // model= of camera_info.txt, "" when unknown
	Kind       string // kind= of camera_info.txt ("akam", "cardless-appfs", ...), "" when unknown
	Source     string // "ssh", "import", "" when unknown
	Size       int64  // total bytes of the partition files found
	Partitions []Partition
	Integrity  Integrity
	// Problems lists what Verify found wrong (file names and short reasons, never file content).
	Problems []string
}

// FromAkam reports whether the backup was made from a camera already running Akam (it then holds
// the Akam APP, not the original firmware).
func (b Backup) FromAkam() bool { return b.Kind == "akam" }

// Age is the time since the backup was made, 0 for a date in the future.
func (b Backup) Age(now time.Time) time.Duration {
	if d := now.Sub(b.Date); d > 0 {
		return d
	}
	return 0
}

var (
	reMtdblock = regexp.MustCompile(`^mtdblock([0-9])\.bin$`)
	reMtd      = regexp.MustCompile(`^mtd([0-9])\.bin$`)
	reDate     = regexp.MustCompile(`^((?:19|20)[0-9]{2})-?(0[1-9]|1[0-2])-?(0[1-9]|[12][0-9]|3[01])(?:-[0-9]+)?$`)
)

// sizes1080 are the 8 partitions of the 1080p (same table as the assistant's backup; a test in
// package cli keeps them equal).
var sizes1080 = []int64{204800, 4096, 4096, 65536, 1572864, 1032192, 262144, 5242880}

// Names of the partitions we are sure about; the others stay unnamed.
var (
	names1080 = map[int]string{7: "app"}
	names2K   = map[int]string{0: "boot", 1: "kernel", 3: "appfs"}
)

// Top is the folder that holds the camera folders for a backup root: <root>/Akam backups when it
// exists, else root itself (the user may have pointed at that folder directly).
func Top(root string) string {
	t := filepath.Join(root, backuploc.Folder)
	if st, err := os.Stat(t); err == nil && st.IsDir() {
		return t
	}
	return root
}

// Cameras lists the camera folders under a backup root, sorted.
func Cameras(root string) []string {
	var out []string
	es, _ := os.ReadDir(Top(root))
	for _, e := range es {
		if e.IsDir() && len(out) < maxCameras {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Scan lists the backups of one camera under a backup root, newest first. It reads names, sizes,
// the first bytes of each partition and the small camera_info.txt; it never hashes (see Verify).
// A missing folder is an empty list, not an error.
func Scan(root, camera string) []Backup {
	cam := filepath.Join(Top(root), backuploc.CameraDir(camera))
	es, err := os.ReadDir(cam)
	if err != nil {
		return nil
	}
	var out []Backup
	for _, e := range es {
		if !e.IsDir() || len(out) >= maxPerCamera { // a symlink is not IsDir here: never followed
			continue
		}
		if b, ok := Read(filepath.Join(cam, e.Name())); ok {
			b.Camera = backuploc.CameraDir(camera)
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].Dir > out[j].Dir
	})
	return out
}

// Read describes one backup folder (false when it holds no partition file at all).
func Read(dir string) (Backup, bool) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return Backup{}, false
	}
	have := map[string]int64{}
	var n1080, n2K int
	for _, e := range es {
		if !e.Type().IsRegular() { // a symlink or a folder is never followed
			continue
		}
		switch {
		case reMtdblock.MatchString(e.Name()):
			n1080++
		case reMtd.MatchString(e.Name()):
			n2K++
		default:
			continue
		}
		if fi, err := e.Info(); err == nil {
			have[e.Name()] = fi.Size()
		}
	}
	if n1080+n2K == 0 {
		return Backup{}, false
	}
	b := Backup{Dir: dir, Integrity: Unchecked}
	switch {
	case n1080 > 0 && n2K == 0:
		b.Layout = Layout1080
	case n2K > 0 && n1080 == 0:
		b.Layout = Layout2K
	}
	for _, p := range layoutParts(b.Layout) {
		sz, ok := have[p.File]
		p.Present = ok
		p.Size = -1
		if ok {
			p.Size = sz
			p.Type = detectType(filepath.Join(dir, p.File), sz)
			b.Size += sz
		}
		b.Partitions = append(b.Partitions, p)
	}
	b.Date = dateOf(dir)
	readInfo(&b)
	return b, true
}

func layoutParts(l Layout) []Partition {
	var out []Partition
	switch l {
	case Layout1080:
		for i, sz := range sizes1080 {
			out = append(out, Partition{File: "mtdblock" + strconv.Itoa(i) + ".bin", Name: names1080[i], Want: sz})
		}
	case Layout2K:
		for i, sz := range appfs.Layout() {
			out = append(out, Partition{File: "mtd" + strconv.Itoa(i) + ".bin", Name: names2K[i], Want: int64(sz)})
		}
	}
	return out
}

func dateOf(dir string) time.Time {
	if m := reDate.FindStringSubmatch(filepath.Base(dir)); m != nil {
		if t, err := time.Parse("20060102", m[1]+m[2]+m[3]); err == nil {
			return t
		}
	}
	if fi, err := os.Stat(dir); err == nil {
		return fi.ModTime().UTC().Truncate(24 * time.Hour)
	}
	return time.Time{}
}

// readInfo reads model=, kind= and source= of camera_info.txt (at most 16 KiB, regular file).
func readInfo(b *Backup) {
	f, err := openRegular(filepath.Join(b.Dir, "camera_info.txt"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxInfoBytes))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimRight(sc.Text(), "\r"), "=")
		if !ok {
			continue
		}
		v = clean(v)
		switch k {
		case "model":
			b.Model = v
		case "kind":
			b.Kind = v
		case "source":
			b.Source = v
		}
	}
}

// clean keeps printable ASCII, at most 64 characters (the file may come from an import).
func clean(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r > 0x20 && r < 0x7f && sb.Len() < 64 {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func openRegular(p string) (*os.File, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return os.Open(p)
}

// detectType names a partition by its first bytes.
func detectType(p string, size int64) string {
	f, err := openRegular(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 8)
	n, _ := io.ReadFull(f, buf)
	return TypeOf(buf[:n], size)
}

// TypeOf names a partition from its first bytes: squashfs, jffs2, uimage, dtb, gzip, xz, empty
// (zero length, erased flash 0xFF or zeroes), "raw" otherwise.
func TypeOf(head []byte, size int64) string {
	if size == 0 || len(head) == 0 {
		return "empty"
	}
	switch {
	case string(head[:min(4, len(head))]) == "hsqs":
		return "squashfs"
	case len(head) >= 2 && (head[0] == 0x85 && head[1] == 0x19 || head[0] == 0x19 && head[1] == 0x85):
		return "jffs2"
	case len(head) >= 4 && head[0] == 0x27 && head[1] == 0x05 && head[2] == 0x19 && head[3] == 0x56:
		return "uimage"
	case len(head) >= 4 && head[0] == 0xd0 && head[1] == 0x0d && head[2] == 0xfe && head[3] == 0xed:
		return "dtb"
	case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return "gzip"
	case len(head) >= 6 && string(head[:6]) == "\xfd7zXZ\x00":
		return "xz"
	}
	if len(head) >= 4 && (head[0] == 0xff || head[0] == 0) {
		same := true
		for _, c := range head {
			same = same && c == head[0]
		}
		if same {
			return "empty"
		}
	}
	return "raw"
}

// Verify reads every partition file and checks it against SHA256SUMS, filling Partition.SHA256,
// Integrity and Problems. It only reads. Cancelling ctx stops it and returns ctx's error.
func Verify(ctx context.Context, b *Backup) error {
	b.Problems = nil
	sums, sumsErr := loadSums(filepath.Join(b.Dir, "SHA256SUMS"))
	want := map[string]string{}
	for _, s := range sums {
		want[s.Name] = s.Hash
	}
	incomplete, failed := false, false
	for i := range b.Partitions {
		p := &b.Partitions[i]
		if !p.Present {
			incomplete = true
			b.Problems = append(b.Problems, p.File+": missing")
			continue
		}
		if p.Size != p.Want {
			incomplete = true
			b.Problems = append(b.Problems, p.File+": size "+strconv.FormatInt(p.Size, 10)+", expected "+strconv.FormatInt(p.Want, 10))
		}
		h, err := hashFile(ctx, filepath.Join(b.Dir, p.File))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed = true
			b.Problems = append(b.Problems, p.File+": cannot be read")
			continue
		}
		p.SHA256 = h
		if w, ok := want[p.File]; ok && w != h {
			failed = true
			b.Problems = append(b.Problems, p.File+": differs from SHA256SUMS")
		}
	}
	switch {
	case sumsErr != nil && !errors.Is(sumsErr, os.ErrNotExist):
		b.Problems = append(b.Problems, "SHA256SUMS: "+sumsErr.Error())
		b.Integrity = Failed
	case failed:
		b.Integrity = Failed
	case incomplete:
		b.Integrity = Incomplete
	case sumsErr != nil: // no SHA256SUMS
		b.Integrity = NoSums
	default:
		b.Integrity = OK
		for _, p := range b.Partitions {
			if _, ok := want[p.File]; !ok {
				b.Problems = append(b.Problems, p.File+": not listed in SHA256SUMS")
				b.Integrity = Incomplete
			}
		}
	}
	return nil
}

func loadSums(p string) ([]SumLine, error) {
	f, err := openRegular(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSumsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSumsBytes {
		return nil, errors.New("too large")
	}
	return ParseSums(data, 64)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func hashFile(ctx context.Context, p string) (string, error) {
	f, err := openRegular(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, ctxReader{ctx, f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
