package appfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Foohx/akam-fw/tools/assistant/internal/squashfs"
)

// Adopting the image that is on a 2K installed before 0.1.0 (flashed by the scripts or by hand): the assistant has no
// record of it, so `update` has neither a rollback source nor a reference for its byte for byte gate. Adopt reads mtd3
// back over SSH (read only, the whole partition, twice, both reads equal), refuses anything that is not an Akam image
// of this camera (never the stock appfs), and returns the bytes; the caller records them as the current image.
// Recording is safe because the image was PROVEN to be on mtd3 by the two reads; the write of the update still starts
// with its own fresh dump that must equal it (flash step (a)).

// ErrStockAppfs: mtd3 holds the camera's own appfs, there is nothing of Akam to update.
var ErrStockAppfs = errors.New("mtd3 holds the camera's original appfs (it equals your backup): there is no Akam image to update. Do the first install instead (appfs-build, then appfs-flash --execute)")

// Adoption is a verified image read back from the camera.
type Adoption struct {
	Image  []byte
	SHA    string
	Legacy bool   // an installation older than 0.1.0 (program named akam2k_rtsp or ak_rtsp, no akamd)
	Files  string // what identified it as Akam, for the screen
}

// InspectImage checks that img is an Akam appfs of the 2K: a squashfs of the size of mtd3 with the Akam boot script
// and a camera program. stock is the original mtd3 (the backup), compared when known. It never talks to the camera.
func InspectImage(img, stock []byte) (*Adoption, error) {
	if len(img) != PartitionSize {
		return nil, fmt.Errorf("mtd3 came back with %d bytes, expected %d", len(img), PartitionSize)
	}
	if string(img[:4]) != squashMagic {
		return nil, errors.New("mtd3 is not a squashfs: it is not an Akam image")
	}
	if stock != nil && bytes.Equal(img, stock) {
		return nil, ErrStockAppfs
	}
	fsr, err := squashfs.Open(bytes.NewReader(img), int64(len(img)))
	if err != nil {
		return nil, fmt.Errorf("mtd3 does not read as a squashfs (%v): not adopted", err)
	}
	has := func(p string) bool { _, e := fsr.ReadFile(p); return e == nil }
	if !has("/akam/akam_flash_boot.sh") {
		return nil, errors.New("mtd3 is a squashfs but holds no /akam/akam_flash_boot.sh: it is not an Akam card-less image (the camera's original appfs, or another firmware): not adopted")
	}
	a := &Adoption{Image: img, SHA: sum(img)}
	switch {
	case has("/bin/akamd"):
		a.Files = "/akam/akam_flash_boot.sh and /bin/akamd"
	case has("/bin/akam2k_rtsp"):
		a.Files, a.Legacy = "/akam/akam_flash_boot.sh and /bin/akam2k_rtsp", true
	case has("/bin/ak_rtsp"):
		a.Files, a.Legacy = "/akam/akam_flash_boot.sh and /bin/ak_rtsp", true
	default:
		return nil, errors.New("mtd3 holds the Akam boot script but no camera program (akamd, akam2k_rtsp or ak_rtsp): not adopted")
	}
	return a, nil
}

// IsLegacyImage reports whether img (any appfs image) is from an installation older than 0.1.0.
func IsLegacyImage(img []byte) bool {
	a, err := InspectImage(img, nil)
	return err == nil && a.Legacy
}

// Adopt reads mtd3 twice and inspects it. stock is the mtd3 of the backup (nil when there is none).
func Adopt(ctx context.Context, dial func(port int) (Conn, error), stock []byte, say func(string)) (*Adoption, error) {
	if say == nil {
		say = func(string) {}
	}
	conn, err := dial(0)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the camera: %w. Nothing was done", err)
	}
	defer conn.Close()
	r, err := conn.Run(ctx, "cat /proc/mtd", nil)
	if err != nil || r.Status != 0 {
		return nil, errors.New("cannot read /proc/mtd on the camera: this is not the layout of the 2K. Nothing was done")
	}
	if !mtd3Re.Match(r.Stdout) {
		return nil, errors.New("mtd3 is not the 0x490000 appfs partition: this is not the 2K. Nothing was done")
	}
	var first []byte
	for pass := 1; pass <= 2; pass++ {
		say(fmt.Sprintf("Reading mtd3 (%d KiB), read %d of 2 (read only)", PartitionSize/1024, pass))
		rr, e := conn.Run(ctx, "dd if=/dev/mtd3 bs=65536 2>/dev/null", nil)
		if e != nil || rr.Status != 0 {
			return nil, errors.New("reading mtd3 failed: nothing was written on the camera")
		}
		if len(rr.Stdout) != PartitionSize {
			return nil, fmt.Errorf("mtd3 came back with %d bytes, expected %d: the link dropped data; retry", len(rr.Stdout), PartitionSize)
		}
		if pass == 1 {
			first = rr.Stdout
		} else if !bytes.Equal(first, rr.Stdout) {
			return nil, errors.New("two reads of mtd3 differ (a flaky link, or the partition changed while reading): not adopted; retry")
		}
	}
	return InspectImage(first, stock)
}

// FindKnownImage looks in dirs (and one level below them) for a file that is exactly the image with this sha256
// (what the scripts left behind: appfs-flashed-*.squashfs, dist/rot2k-appfs/appfs-akam.squashfs). "" when none.
func FindKnownImage(sha string, dirs []string) string {
	var scan func(dir string, depth int) string
	scan = func(dir string, depth int) string {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return ""
		}
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if depth > 0 {
					if f := scan(p, depth-1); f != "" {
						return f
					}
				}
				continue
			}
			if !e.Type().IsRegular() || !(strings.HasSuffix(e.Name(), ".squashfs") || strings.HasSuffix(e.Name(), ".bin")) {
				continue
			}
			if st, err := e.Info(); err != nil || st.Size() != PartitionSize {
				continue
			}
			if b, err := os.ReadFile(p); err == nil && sum(b) == sha {
				return p
			}
		}
		return ""
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if f := scan(d, 1); f != "" {
			return f
		}
	}
	return ""
}
