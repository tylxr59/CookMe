package thumbs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// photo is a noisy image, so it doesn't compress to almost nothing. The
// top-left quarter is red, to tell which way is up; with alpha, the left half
// is transparent.
func photo(w, h int, alpha bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(2463534242)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			p := img.Pix[y*img.Stride+x*4 : y*img.Stride+x*4+4]
			switch {
			case alpha && x < w/2:
				p[0], p[1], p[2], p[3] = 0, 0, 0, 0
			case x < w/4 && y < h/4:
				p[0], p[1], p[2], p[3] = 255, 0, uint8(seed&63), 255
			default:
				p[0], p[1], p[2], p[3] = uint8(seed&63), uint8(seed>>8&63)+96, uint8(seed>>16&63), 255
			}
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withSegments inserts JPEG segments after the start marker.
func withSegments(jpg []byte, segs ...[]byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	for _, s := range segs {
		out = append(out, s...)
	}
	return append(out, jpg[2:]...)
}

func segment(marker byte, body []byte) []byte {
	s := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(s[2:], uint16(len(body)+2))
	return append(s, body...)
}

func exifSegment(orientation uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08") // big-endian, IFD at 8
	tiff = append(tiff, 0, 1)                    // one entry
	entry := make([]byte, 12)
	binary.BigEndian.PutUint16(entry[0:], 0x0112)
	binary.BigEndian.PutUint16(entry[2:], 3) // SHORT
	binary.BigEndian.PutUint32(entry[4:], 1)
	binary.BigEndian.PutUint16(entry[8:], orientation)
	tiff = append(tiff, entry...)
	tiff = append(tiff, 0, 0, 0, 0)
	return segment(0xE1, append([]byte("Exif\x00\x00"), tiff...))
}

func setup(t *testing.T, files map[string][]byte) *Maker {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "images")
	os.MkdirAll(src, 0o755)
	for name, data := range files {
		os.WriteFile(filepath.Join(src, name), data, 0o644)
	}
	return New(src, filepath.Join(dir, "thumbs"))
}

func decode(t *testing.T, p string) (image.Image, string) {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img, format
}

func TestCopyCoversACard(t *testing.T) {
	m := setup(t, map[string][]byte{
		"wide.jpg": encodeJPEG(t, photo(800, 400, false)),
		"tall.jpg": encodeJPEG(t, photo(500, 1000, false)),
	})
	for name, want := range map[string]image.Point{
		"wide.jpg": {600, 300}, // as tall as a 400x300 card
		"tall.jpg": {400, 800}, // as wide as one
	} {
		p, err := m.Path(name, 400)
		if err != nil {
			t.Fatal(name, err)
		}
		img, format := decode(t, p)
		if got := img.Bounds().Size(); got != want || format != "jpeg" {
			t.Fatalf("%s: %v %s, want %v", name, got, format, want)
		}
		info, _ := os.Stat(p)
		orig, _ := os.Stat(filepath.Join(m.Src, name))
		if info.Size() >= orig.Size() {
			t.Fatalf("%s: copy isn't smaller", name)
		}
		// The second time, it's read from the cache.
		if again, err := m.Path(name, 400); err != nil || again != p {
			t.Fatal(again, err)
		}
	}
}

func TestOriginalWhenBest(t *testing.T) {
	var g bytes.Buffer
	gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 1200, 900), color.Palette{color.White, color.Black}), nil)
	m := setup(t, map[string][]byte{
		"small.jpg":  encodeJPEG(t, photo(420, 300, false)),
		"anim.gif":   g.Bytes(),
		"broken.jpg": []byte("not a photo"),
	})
	for _, c := range []struct {
		name string
		w    int
	}{{"small.jpg", 400}, {"anim.gif", 400}, {"broken.jpg", 400}, {"small.jpg", 123}, {"../small.jpg", 400}, {".hidden", 400}} {
		if _, err := m.Path(c.name, c.w); !errors.Is(err, ErrOriginal) {
			t.Fatalf("%s at %d: %v, want the original", c.name, c.w, err)
		}
	}
	if _, err := m.Path("missing.jpg", 400); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}

// Browsers turn a photo by its EXIF orientation; the copy has no EXIF, so it
// must be turned already. Its color profile is kept.
func TestOrientationAndColorProfile(t *testing.T) {
	icc := segment(0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), bytes.Repeat([]byte{7}, 200)...))
	stored := encodeJPEG(t, photo(800, 600, false)) // landscape as stored
	m := setup(t, map[string][]byte{
		"turned.jpg": withSegments(stored, exifSegment(6), icc),
	})
	p, err := m.Path("turned.jpg", 400)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := decode(t, p)
	// Shown turned clockwise: portrait, 400 wide to cover the card, and
	// the red corner that was top-left is now top-right.
	if got := img.Bounds().Size(); got != (image.Point{400, 533}) {
		t.Fatalf("size %v", got)
	}
	r, g, _, _ := img.At(390, 10).RGBA()
	if r>>8 < 200 || g>>8 > 80 {
		t.Fatalf("top-right isn't red: %d %d", r>>8, g>>8)
	}
	data, _ := os.ReadFile(p)
	if !bytes.Contains(data, []byte("ICC_PROFILE")) {
		t.Fatal("color profile dropped")
	}
	if o, _ := jpegMetadata(data); o != 0 {
		t.Fatalf("copy still says orientation %d", o)
	}
}

func TestOrientAll(t *testing.T) {
	// A 3x2 image with distinct pixels; each orientation must put the
	// stored top-left pixel where EXIF says it's shown.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range src.Pix {
		src.Pix[i] = uint8(i)
	}
	corner := map[int]image.Point{ // where stored (0,0) lands
		1: {0, 0}, 2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 2}, 8: {0, 2},
	}
	for o, at := range corner {
		dst := orient(src, o)
		if o >= 5 && dst.Bounds().Size() != (image.Point{2, 3}) {
			t.Fatalf("%d: size %v", o, dst.Bounds().Size())
		}
		if dst.RGBAAt(at.X, at.Y) != src.RGBAAt(0, 0) {
			t.Fatalf("orientation %d: top-left pixel isn't at %v", o, at)
		}
	}
}

func TestTransparencyKept(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, photo(800, 600, true))
	m := setup(t, map[string][]byte{"clear.png": b.Bytes()})
	p, err := m.Path("clear.png", 400)
	if err != nil {
		t.Fatal(err)
	}
	img, format := decode(t, p)
	if format != "png" {
		t.Fatalf("format %s", format)
	}
	if _, _, _, a := img.At(5, 100).RGBA(); a != 0 {
		t.Fatal("transparency lost")
	}
}

// A photo replaced by hand gets a new copy, and the old copy goes.
func TestReplacedPhoto(t *testing.T) {
	m := setup(t, map[string][]byte{"a.jpg": encodeJPEG(t, photo(800, 600, false))})
	first, err := m.Path("a.jpg", 400)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(m.Src, "a.jpg")
	os.WriteFile(src, encodeJPEG(t, photo(600, 800, false)), 0o644)
	later := time.Now().Add(time.Minute)
	os.Chtimes(src, later, later)
	second, err := m.Path("a.jpg", 400)
	if err != nil || second == first {
		t.Fatal(second, err)
	}
	if img, _ := decode(t, second); img.Bounds().Dx() != 400 || img.Bounds().Dy() != 533 {
		t.Fatalf("stale copy: %v", img.Bounds())
	}
	if _, err := os.Stat(first); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("old copy kept")
	}
}

func TestPrune(t *testing.T) {
	m := setup(t, map[string][]byte{
		"keep.jpg": encodeJPEG(t, photo(800, 600, false)),
		"gone.jpg": encodeJPEG(t, photo(1000, 750, false)),
	})
	keep, _ := m.Path("keep.jpg", 400)
	gone, _ := m.Path("gone.jpg", 800)
	os.Remove(filepath.Join(m.Src, "gone.jpg"))
	m.Prune()
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("pruned a copy in use")
	}
	if _, err := os.Stat(gone); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("kept a copy of a deleted photo")
	}
}

// Many cards asking for the same copy at once get the same file.
func TestConcurrentRequests(t *testing.T) {
	m := setup(t, map[string][]byte{"a.jpg": encodeJPEG(t, photo(1000, 750, false))})
	var wg sync.WaitGroup
	paths := make([]string, 16)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := m.Path("a.jpg", 400+400*(i%2))
			if err != nil {
				t.Error(err)
			}
			paths[i] = p
		}()
	}
	wg.Wait()
	for i := 2; i < len(paths); i++ {
		if paths[i] != paths[i%2] {
			t.Fatalf("different copies: %s %s", paths[i], paths[i%2])
		}
	}
}
