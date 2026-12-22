// Package thumbs makes smaller copies of recipe photos for the gallery.
//
// Photos are often 1500 pixels or more across, but a gallery card shows them
// a few hundred pixels wide, so a tablet would download and decode several
// times the pixels it draws. A copy is made the first time it's asked for
// and kept in its own folder, named after the photo's modification time and
// size, so a photo replaced by hand gets a new copy. The folder is only a
// cache: deleting it is safe.
package thumbs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // so GIFs are recognized, and served as they are
	"image/jpeg"
	"image/png"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"image/draw"

	_ "golang.org/x/image/webp"
)

// Widths are the sizes a copy can be asked for, in pixels. Cards are 250 to
// 380 CSS pixels wide: 400 suits a standard screen, 600 a tablet's 2x screen
// with three or four columns, and 800 larger cards on 2x screens. Keeping to
// a few sizes keeps the cache small.
var Widths = []int{400, 600, 800}

// ValidWidth reports whether w is one of Widths.
func ValidWidth(w int) bool {
	for _, v := range Widths {
		if v == w {
			return true
		}
	}
	return false
}

const (
	// cardAspect is a card's height over its width (4:3). A copy must cover
	// a card, so a wide photo is sized by its height.
	cardAspect = 0.75
	// maxPixels refuses to decode images that would take too much memory.
	maxPixels = 40_000_000
	quality   = 80
)

// namePattern matches photo names Grubmoire saves, so a name is always safe to
// use in a file name here.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,200}$`)

// Maker makes and keeps copies of the photos in Src under Dir.
type Maker struct {
	Src string
	Dir string

	sem      chan struct{} // limits decodes running at once
	mu       sync.Mutex
	inflight map[string]*call
}

type call struct {
	done chan struct{}
	path string
	err  error
}

// New returns a Maker. Copies are made two at a time, since decoding a large
// photo takes tens of megabytes.
func New(src, dir string) *Maker {
	return &Maker{Src: src, Dir: dir, sem: make(chan struct{}, 2), inflight: map[string]*call{}}
}

// ErrOriginal means the original photo should be served: it's small enough
// already, in a format this can't read, or a copy wouldn't be smaller.
var ErrOriginal = errors.New("use the original photo")

// Path returns the file to serve for name at width w, making it if needed.
// It returns ErrOriginal when the original should be served instead, and an
// error satisfying errors.Is(err, fs.ErrNotExist) when there's no such photo.
func (m *Maker) Path(name string, w int) (string, error) {
	if !namePattern.MatchString(name) || !ValidWidth(w) {
		return "", ErrOriginal
	}
	// Through os.Root, like the photos themselves, so a link can't lead
	// outside the folder.
	root, err := os.OpenRoot(m.Src)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fs.ErrNotExist
	}
	key := fmt.Sprintf("%d/%s~%d-%d", w, name, info.ModTime().UnixNano(), info.Size())

	// A copy, or a note that the original is best, may already be there.
	for _, ext := range []string{".jpg", ".png"} {
		if _, err := os.Stat(filepath.Join(m.Dir, key+ext)); err == nil {
			return filepath.Join(m.Dir, key+ext), nil
		}
	}
	if _, err := os.Stat(filepath.Join(m.Dir, key+".orig")); err == nil {
		return "", ErrOriginal
	}

	// Several cards asking at once share one decode.
	m.mu.Lock()
	if c, ok := m.inflight[key]; ok {
		m.mu.Unlock()
		<-c.done
		return c.path, c.err
	}
	c := &call{done: make(chan struct{})}
	m.inflight[key] = c
	m.mu.Unlock()

	c.path, c.err = m.make(root, name, w, key)
	m.mu.Lock()
	delete(m.inflight, key)
	m.mu.Unlock()
	close(c.done)
	return c.path, c.err
}

func (m *Maker) make(root *os.Root, name string, w int, key string) (string, error) {
	m.sem <- struct{}{}
	defer func() { <-m.sem }()

	data, err := root.ReadFile(name)
	if err != nil {
		return "", err
	}
	out, ext, err := resize(data, w)
	if errors.Is(err, ErrOriginal) {
		m.save(name, w, key, ".orig", nil)
		return "", ErrOriginal
	}
	if err != nil {
		// Not a photo this can read (AVIF, say, or a broken file): the
		// browser may still manage the original.
		log.Printf("thumbnail %s: %v", name, err)
		return "", ErrOriginal
	}
	return m.save(name, w, key, ext, out)
}

// save writes a copy (or the note that the original is best) and removes
// copies of older versions of the photo. If the folder can't be written to,
// the original is served.
func (m *Maker) save(name string, w int, key, ext string, data []byte) (string, error) {
	target := filepath.Join(m.Dir, key+ext)
	dir := filepath.Dir(target)
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		err = writeAtomic(target, data)
	}
	if err != nil {
		if ext != ".orig" {
			log.Printf("save thumbnail %s: %v", name, err)
		}
		return "", ErrOriginal
	}
	// Names only hold [A-Za-z0-9._-], so they're safe in a glob.
	old, _ := filepath.Glob(filepath.Join(dir, name+"~*"))
	for _, p := range old {
		if p != target {
			os.Remove(p)
		}
	}
	return target, nil
}

// resize decodes a photo and scales it to cover a card w pixels wide.
func resize(data []byte, w int) ([]byte, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if format == "gif" {
		return nil, "", ErrOriginal // may be animated
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, "", fmt.Errorf("%dx%d is too large to resize", cfg.Width, cfg.Height)
	}
	var orientation int
	var icc [][]byte
	if format == "jpeg" {
		orientation, icc = jpegMetadata(data)
	}
	// The size as shown: orientations 5 to 8 turn the photo on its side.
	width, height := cfg.Width, cfg.Height
	if orientation >= 5 && orientation <= 8 {
		width, height = height, width
	}
	// Scale so the copy covers a w by 3w/4 card, as the card's
	// object-fit: cover would.
	scale := max(float64(w)/float64(width), cardAspect*float64(w)/float64(height))
	if scale >= 0.9 {
		return nil, "", ErrOriginal // little to gain
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	dst := shrink(rgba, max(1, int(float64(b.Dx())*scale+0.5)), max(1, int(float64(b.Dy())*scale+0.5)))
	// The copy has no EXIF, so turn it the way browsers turn the original.
	dst = orient(dst, orientation)

	var out bytes.Buffer
	ext := ".jpg"
	if format != "jpeg" && !dst.Opaque() {
		// Keep transparency.
		ext = ".png"
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, dst)
	} else {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality})
	}
	if err != nil {
		return nil, "", err
	}
	data2 := out.Bytes()
	if ext == ".jpg" && len(icc) > 0 {
		data2 = withICC(data2, icc)
	}
	if len(data2) >= len(data) {
		return nil, "", ErrOriginal
	}
	return data2, ext, nil
}

func writeAtomic(target string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

// Warm makes any missing copies, one photo at a time, so the first visit to
// the gallery after photos are added doesn't wait on them. It leaves room for
// copies people ask for meanwhile, and stops when ctx is done.
func (m *Maker) Warm(ctx context.Context) {
	entries, err := os.ReadDir(m.Src)
	if err != nil {
		return
	}
	made := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !namePattern.MatchString(e.Name()) {
			continue
		}
		for _, w := range Widths {
			if ctx.Err() != nil {
				return
			}
			if _, err := m.Path(e.Name(), w); err == nil {
				made++
			}
		}
	}
	if made > 0 {
		log.Printf("photo copies for the gallery are ready (%d)", made)
	}
}

// Prune removes copies of photos that are gone. Copies of older versions of a
// photo are removed when a new copy is made.
func (m *Maker) Prune() {
	for _, w := range Widths {
		entries, err := os.ReadDir(filepath.Join(m.Dir, fmt.Sprint(w)))
		if err != nil {
			continue
		}
		for _, e := range entries {
			name, _, ok := strings.Cut(e.Name(), "~")
			if !ok {
				continue
			}
			if _, err := os.Stat(filepath.Join(m.Src, name)); errors.Is(err, fs.ErrNotExist) {
				os.Remove(filepath.Join(m.Dir, fmt.Sprint(w), e.Name()))
			}
		}
	}
}
