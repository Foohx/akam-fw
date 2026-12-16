package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/backuploc"
)

// Moving the backup folder: the backups of every camera are copied to the new folder, each file is read
// back and compared with the source, and only then (when the user chose Move and confirmed) are the old
// copies removed. A copy that does not verify is removed and the source is never touched before that.

// Marker is the file kept in the new "Akam backups" folder while a copy runs.
const Marker = ".akam-migrating"

// Plan is what a migration will copy.
type Plan struct {
	FromTop, ToTop string
	Items          []Backup
	Bytes          int64
	Cameras        int
}

// PlanMigration lists the backups under fromRoot to bring to toRoot (both are the folders that hold
// "Akam backups"). It refuses a destination inside the source or the source inside the destination.
func PlanMigration(fromRoot, toRoot string) (Plan, error) {
	from, to := Top(fromRoot), filepath.Join(toRoot, backuploc.Folder)
	af, err1 := filepath.Abs(from)
	at, err2 := filepath.Abs(to)
	if err1 != nil || err2 != nil {
		return Plan{}, errors.New("cannot resolve the folders")
	}
	if af == at || strings.HasPrefix(at+string(filepath.Separator), af+string(filepath.Separator)) || strings.HasPrefix(af+string(filepath.Separator), at+string(filepath.Separator)) {
		return Plan{}, errors.New("the new folder and the current one contain each other")
	}
	if sameDir(fromRoot, toRoot) || sameDir(from, to) {
		return Plan{}, errors.New("the new folder is the same folder as the current one (a link or another spelling of it)")
	}
	// containment again, with the links resolved: a link into the source is the source
	if rf, rt := realPath(fromRoot), realPath(toRoot); rf != "" && rt != "" {
		sep := string(filepath.Separator)
		if strings.HasPrefix(rt+sep, rf+sep) || strings.HasPrefix(rf+sep, rt+sep) {
			return Plan{}, errors.New("the new folder and the current one contain each other")
		}
	}
	p := Plan{FromTop: af, ToTop: at}
	cams := map[string]bool{}
	for _, c := range Cameras(fromRoot) {
		for _, b := range Scan(fromRoot, c) {
			b.Camera = c
			p.Items = append(p.Items, b)
			p.Bytes += b.Size
			cams[c] = true
		}
	}
	p.Cameras = len(cams)
	return p, nil
}

// sameDir says whether two paths are the same folder on disk (links, another case on a case-insensitive
// system); a path that cannot be examined is not the same.
func sameDir(a, b string) bool {
	sa, e1 := os.Stat(a)
	sb, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(sa, sb)
}

func realPath(p string) string {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	a, err := filepath.Abs(r)
	if err != nil {
		return ""
	}
	return a
}

func hashOf(p string) (string, int64, error) {
	f, err := openRegular(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// copyFile copies src to dst (0600, never replacing), hashing the source while it is read, then reads
// the copy back and compares.
func copyFile(ctx context.Context, src, dst string, progress func(n int64)) error {
	in, err := openRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			total += int64(n)
			if progress != nil {
				progress(int64(n))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	got, n, err := hashOf(dst)
	if err != nil || n != total || got != hex.EncodeToString(h.Sum(nil)) {
		return fmt.Errorf("the copy of %s does not match the original", filepath.Base(src))
	}
	return nil
}

func sameFiles(a, b string) bool {
	es, err := os.ReadDir(a)
	if err != nil {
		return false
	}
	for _, e := range es {
		if !e.Type().IsRegular() {
			continue
		}
		ha, na, e1 := hashOf(filepath.Join(a, e.Name()))
		hb, nb, e2 := hashOf(filepath.Join(b, e.Name()))
		if e1 != nil || e2 != nil || ha != hb || na != nb {
			return false
		}
	}
	return true
}

// Copied is one backup that now exists, verified, in the new folder.
type Copied struct {
	From string // the source folder
	To   string // the verified copy
}

// Run copies every backup of the plan; progress gets the bytes copied so far. It is safe to run again
// after an interruption: a copy that is already complete and identical is kept as it is. On an error the
// copy being made is removed; the sources are never modified.
func (p Plan) Run(ctx context.Context, progress func(done, total int64)) ([]Copied, error) {
	if err := os.MkdirAll(p.ToTop, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(p.ToTop, Marker), []byte("a copy of backups is running; run it again if it was interrupted\n"), 0o600); err != nil {
		return nil, err
	}
	var done int64
	step := func(n int64) {
		done = min(done+n, p.Bytes) // the plan counts the partitions; the small text files ride along
		if progress != nil {
			progress(done, p.Bytes)
		}
	}
	var out []Copied
	for _, b := range p.Items {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		camDir := filepath.Join(p.ToTop, filepath.Base(filepath.Dir(b.Dir)))
		if err := os.MkdirAll(camDir, 0o700); err != nil {
			return out, err
		}
		dst := filepath.Join(camDir, filepath.Base(b.Dir))
		if st, err := os.Stat(dst); err == nil && st.IsDir() {
			if sameFiles(b.Dir, dst) {
				out = append(out, Copied{b.Dir, dst})
				step(b.Size)
				continue
			}
			for i := 2; ; i++ { // another backup already has that name: keep both
				alt := fmt.Sprintf("%s-%d", dst, i)
				if _, err := os.Stat(alt); err != nil {
					dst = alt
					break
				}
			}
		}
		if err := os.Mkdir(dst, 0o700); err != nil {
			return out, err
		}
		es, err := os.ReadDir(b.Dir)
		if err == nil {
			for _, e := range es {
				if !e.Type().IsRegular() { // links and folders are not backups' content
					continue
				}
				if err = copyFile(ctx, filepath.Join(b.Dir, e.Name()), filepath.Join(dst, e.Name()), step); err != nil {
					break
				}
			}
		}
		if err != nil {
			_ = os.RemoveAll(dst) // never leave a half copy that looks like a backup
			return out, err
		}
		out = append(out, Copied{b.Dir, dst})
	}
	_ = os.Remove(filepath.Join(p.ToTop, Marker))
	return out, nil
}

// RemoveSources deletes the files of the old copies of the backups that were verified in the new folder
// (read again and compared once more right before), then the folders that are left empty; a folder that
// holds anything else stays. It returns how many backups were removed.
func RemoveSources(copied []Copied) (int, error) {
	n := 0
	for _, c := range copied {
		if sameDir(c.To, c.From) {
			return n, fmt.Errorf("%s and its copy are the same folder: nothing more was deleted", filepath.Base(c.From))
		}
		if !sameFiles(c.To, c.From) { // every file of the copy is still identical to its original
			return n, fmt.Errorf("%s no longer matches its copy: nothing more was deleted", filepath.Base(c.From))
		}
		// only the files that were copied are removed; a folder that holds anything else stays
		es, err := os.ReadDir(c.To)
		if err != nil {
			return n, err
		}
		for _, e := range es { // exactly the files that were copied
			if e.Type().IsRegular() {
				src, dst := filepath.Join(c.From, e.Name()), filepath.Join(c.To, e.Name())
				ss, e1 := os.Stat(src)
				sd, e2 := os.Stat(dst)
				if e2 != nil || (e1 == nil && os.SameFile(ss, sd)) {
					return n, fmt.Errorf("%s has no separate copy: nothing more was deleted", e.Name())
				}
				if err := os.Remove(src); err != nil && !os.IsNotExist(err) {
					return n, err
				}
			}
		}
		_ = os.Remove(c.From)
		n++
		_ = os.Remove(filepath.Dir(c.From)) // only when empty
	}
	return n, nil
}
