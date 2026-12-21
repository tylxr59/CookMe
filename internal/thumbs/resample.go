package thumbs

import (
	"image"
	"math"
)

// shrink scales src down to w by h pixels with a triangle (bilinear) filter
// widened by the scale factor, so every source pixel counts and there's no
// aliasing. It's done in two passes, across then down, with the weights
// worked out once per column and row: several times faster than the general
// scalers in golang.org/x/image/draw, at the same quality for shrinking.
// src is premultiplied, so filtering it is correct at transparent edges.
func shrink(src *image.RGBA, w, h int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()

	// Across: sw x sh -> w x sh.
	xs := weights(sw, w)
	mid := make([]float32, w*sh*4)
	for y := 0; y < sh; y++ {
		row := src.Pix[y*src.Stride : y*src.Stride+sw*4]
		out := mid[y*w*4 : (y+1)*w*4]
		for x, wt := range xs {
			var r, g, b, a float32
			px := row[wt.start*4 : (wt.start+len(wt.f))*4]
			for k, f := range wt.f {
				p := px[k*4 : k*4+4 : k*4+4]
				r += f * float32(p[0])
				g += f * float32(p[1])
				b += f * float32(p[2])
				a += f * float32(p[3])
			}
			o := out[x*4 : x*4+4 : x*4+4]
			o[0], o[1], o[2], o[3] = r, g, b, a
		}
	}

	// Down: w x sh -> w x h, a whole row at a time so memory is read in
	// order.
	ys := weights(sh, h)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	acc := make([]float32, w*4)
	for y, wt := range ys {
		clear(acc)
		for k, f := range wt.f {
			row := mid[(wt.start+k)*w*4 : (wt.start+k+1)*w*4]
			for i, v := range row {
				acc[i] += f * v
			}
		}
		out := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
		for i, v := range acc {
			out[i] = clamp(v)
		}
	}
	return dst
}

// span is the source pixels and weights for one output pixel.
type span struct {
	start int
	f     []float32
}

// weights works out, for each of n output pixels, which of the size input
// pixels it covers and how much each counts.
func weights(size, n int) []span {
	scale := float64(size) / float64(n) // > 1 when shrinking
	support := max(scale, 1)            // the triangle's half-width
	out := make([]span, n)
	for i := range out {
		center := (float64(i) + 0.5) * scale
		lo := max(int(math.Floor(center-support)), 0)
		hi := min(int(math.Ceil(center+support)), size)
		f := make([]float32, 0, hi-lo)
		var sum float64
		for j := lo; j < hi; j++ {
			d := math.Abs((float64(j) + 0.5 - center) / support)
			wt := max(1-d, 0)
			f = append(f, float32(wt))
			sum += wt
		}
		// Normalize, so a flat color stays the same color.
		for k := range f {
			f[k] = float32(float64(f[k]) / sum)
		}
		out[i] = span{lo, f}
	}
	return out
}

func clamp(v float32) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}
