package squashfs

import (
	"bytes"
	"math/rand"
	"os"
	"os/exec"
	"testing"

	"github.com/ulikunitz/xz"
)

// synthetic returns n bytes that mix literals, near and far repeats, and runs, from a fixed seed.
func synthetic(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	words := make([][]byte, 64)
	for i := range words {
		w := make([]byte, 3+r.Intn(20))
		r.Read(w)
		words[i] = w
	}
	var b []byte
	for len(b) < n {
		switch r.Intn(6) {
		case 0:
			b = append(b, words[r.Intn(len(words))]...)
		case 1:
			if len(b) > 8 {
				d := 1 + r.Intn(min(len(b), 70000))
				l := 2 + r.Intn(300)
				for i := 0; i < l; i++ {
					b = append(b, b[len(b)-d])
				}
			}
		case 2:
			b = append(b, bytes.Repeat([]byte{byte(r.Intn(256))}, 1+r.Intn(500))...)
		default:
			for i := r.Intn(12); i >= 0; i-- {
				b = append(b, byte(r.Intn(256)))
			}
		}
	}
	return b[:n]
}

func TestLZMA2EncodeRoundTrip(t *testing.T) {
	random := make([]byte, 70000)
	rand.New(rand.NewSource(7)).Read(random)
	cases := map[string][]byte{
		"one byte":   {0x41},
		"two bytes":  {1, 1},
		"three":      {1, 2, 3},
		"zeros":      make([]byte, 131072),
		"synthetic":  synthetic(1, 131072),
		"synthetic2": synthetic(2, 8192),
		"random":     random,
		"text":       bytes.Repeat([]byte("the quick brown fox jumps over the lazy dog\n"), 3000),
	}
	// compressible data whose xz stream needs several 64 KiB LZMA2 chunks: noise with rare repeats
	big := make([]byte, 1<<20)
	rr := rand.New(rand.NewSource(3))
	for i := range big {
		big[i] = byte(rr.Intn(40))
	}
	cases["multi chunk"] = big
	xzOK := exec.Command("xz", "--version").Run() == nil
	for name, src := range cases {
		out, err := xzEncode(src, 1<<20)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := xzDecode(out, len(src)+1)
		if err != nil || !bytes.Equal(got, src) {
			t.Fatalf("%s: round trip with xzDecode: %v", name, err)
		}
		lib, err := xz.NewReader(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(lib); err != nil || !bytes.Equal(buf.Bytes(), src) {
			t.Fatalf("%s: round trip with the xz library: %v", name, err)
		}
		if xzOK {
			c := exec.Command("xz", "-dc")
			c.Stdin = bytes.NewReader(out)
			d, err := c.Output()
			if err != nil || !bytes.Equal(d, src) {
				t.Fatalf("%s: liblzma refuses or changes the stream: %v", name, err)
			}
		}
	}
}

func TestLZMA2EncodeIsDeterministic(t *testing.T) {
	src := synthetic(5, 100000)
	a, _ := xzEncode(src, 131072)
	b, _ := xzEncode(src, 131072)
	if !bytes.Equal(a, b) {
		t.Fatal("two encodings of the same data differ")
	}
}

// The reason of the encoder: the APP partition of the 2K camera is 4.5 MiB, mksquashfs (liblzma) fits the
// image in 4.4 MiB and the greedy encoder of the xz library did not (10% to 20% bigger blocks). The blocks of
// this test binary (machine code, like the camera's binaries) must stay close to liblzma and well below the
// library.
func TestLZMA2EncodeRatioOnMachineCode(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Skip(err)
	}
	const bs, nblk = 131072, 12
	if len(data) < bs*(nblk+2) {
		t.Skip("test binary too small")
	}
	data = data[bs : bs*(nblk+1)]
	xzOK := exec.Command("xz", "--version").Run() == nil
	var mine, lib, ref int
	for o := 0; o < len(data); o += bs {
		blk := data[o : o+bs]
		out, _ := xzEncode(blk, bs)
		mine += len(out)
		lib += len(xzStream(t, blk, xz.WriterConfig{CheckSum: xz.CRC32, DictCap: bs}))
		if xzOK {
			c := exec.Command("xz", "-9e", "-c", "--check=crc32", "--lzma2=dict=128KiB")
			c.Stdin = bytes.NewReader(blk)
			o, err := c.Output()
			if err != nil {
				t.Fatal(err)
			}
			ref += len(o)
		}
	}
	t.Logf("blocks of machine code: encoder %d, xz library %d, xz -9e %d", mine, lib, ref)
	if float64(mine) > 0.95*float64(lib) {
		t.Errorf("encoder %d bytes is not at least 5%% under the xz library (%d)", mine, lib)
	}
	if xzOK && float64(mine) > 1.04*float64(ref) {
		t.Errorf("encoder %d bytes is more than 4%% over xz -9e (%d)", mine, ref)
	}
}

// An input larger than the declared dictionary is refused: its matches could reach past what the camera's
// decoder keeps.
func TestXZEncodeRefusesInputOverDictionary(t *testing.T) {
	if _, err := xzEncode(make([]byte, 8193), 8192); err == nil {
		t.Fatal("xzEncode accepted 8193 bytes with an 8192-byte dictionary")
	}
	if _, err := xzEncode(make([]byte, 8192), 8192); err != nil {
		t.Fatalf("xzEncode refused input equal to the dictionary: %v", err)
	}
}

// Zeros compress to almost nothing, so only the 2 MiB unpacked limit of an LZMA2 chunk ends the chunks:
// a 5 MiB run must still decode back exactly.
func TestLZMA2ChunkUnpackedLimit(t *testing.T) {
	src := make([]byte, 5<<20)
	out, err := xzEncode(src, len(src))
	if err != nil {
		t.Fatal(err)
	}
	got, err := xzDecode(out, len(src))
	if err != nil || !bytes.Equal(got, src) {
		t.Fatalf("5 MiB of zeros did not round-trip (err %v, %d bytes back)", err, len(got))
	}
}
