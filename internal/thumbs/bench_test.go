package thumbs

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/draw"
)

// Resizing the real sample photos (../../data/images), the first time a
// gallery is shown after they're added.
func BenchmarkResize(b *testing.B) {
	files, _ := filepath.Glob("../../data/images/*.jp*g")
	if len(files) == 0 {
		b.Skip("no sample photos")
	}
	var data []byte
	for _, f := range files { // the largest
		if d, _ := os.ReadFile(f); len(d) > len(data) {
			data = d
		}
	}
	b.Run("decode", func(b *testing.B) {
		for b.Loop() {
			jpeg.Decode(bytes.NewReader(data))
		}
	})
	src, _ := jpeg.Decode(bytes.NewReader(data))
	for name, k := range map[string]draw.Scaler{"CatmullRom": draw.CatmullRom, "BiLinear": draw.BiLinear, "ApproxBiLinear": draw.ApproxBiLinear} {
		b.Run(name, func(b *testing.B) {
			dst := image.NewRGBA(image.Rect(0, 0, 800, 800*src.Bounds().Dy()/src.Bounds().Dx()))
			for b.Loop() {
				k.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
			}
		})
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
	b.Run("toRGBA", func(b *testing.B) {
		for b.Loop() {
			draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
		}
	})
	b.Run("CatmullRomFromRGBA", func(b *testing.B) {
		dst := image.NewRGBA(image.Rect(0, 0, 800, 800*src.Bounds().Dy()/src.Bounds().Dx()))
		for b.Loop() {
			draw.CatmullRom.Scale(dst, dst.Bounds(), rgba, rgba.Bounds(), draw.Src, nil)
		}
	})
	b.Run("shrink", func(b *testing.B) {
		for b.Loop() {
			shrink(rgba, 800, 800*src.Bounds().Dy()/src.Bounds().Dx())
		}
	})
	// How close shrink's result is to CatmullRom's, in dB (over 35 is very
	// close).
	ref := image.NewRGBA(image.Rect(0, 0, 800, 800*src.Bounds().Dy()/src.Bounds().Dx()))
	draw.CatmullRom.Scale(ref, ref.Bounds(), rgba, rgba.Bounds(), draw.Src, nil)
	got := shrink(rgba, ref.Bounds().Dx(), ref.Bounds().Dy())
	var se float64
	for i := range ref.Pix {
		d := float64(ref.Pix[i]) - float64(got.Pix[i])
		se += d * d
	}
	b.Logf("PSNR vs CatmullRom: %.1f dB", 10*math.Log10(255*255/(se/float64(len(ref.Pix)))))
	b.Run("full/800", func(b *testing.B) {
		for b.Loop() {
			resize(data, 800)
		}
	})
}
