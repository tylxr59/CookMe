package thumbs

import (
	"bytes"
	"encoding/binary"
	"image"
)

// jpegMetadata reads a JPEG's EXIF orientation (1 to 8, or 0 if none) and
// its ICC color profile segments, which the copy needs to look the same as
// the original. Anything malformed is ignored.
func jpegMetadata(data []byte) (orientation int, icc [][]byte) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0, nil
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return orientation, icc
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan, end of image
			return orientation, icc
		}
		if marker == 0xFF || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			i++
			continue
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return orientation, icc
		}
		seg := data[i : i+2+n]
		body := seg[4:]
		switch {
		case marker == 0xE1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) && orientation == 0:
			orientation = exifOrientation(body[6:])
		case marker == 0xE2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")):
			icc = append(icc, seg)
		}
		i += 2 + n
	}
	return orientation, icc
}

// exifOrientation finds tag 0x0112 in the first IFD of a TIFF header.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0
	}
	count := int(order.Uint16(tiff[ifd:]))
	for k := 0; k < count; k++ {
		e := ifd + 2 + 12*k
		if e+12 > len(tiff) {
			return 0
		}
		if order.Uint16(tiff[e:]) == 0x0112 {
			if v := int(order.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}

// withICC puts ICC profile segments right after a JPEG's start marker.
func withICC(jpg []byte, icc [][]byte) []byte {
	if len(jpg) < 2 {
		return jpg
	}
	out := make([]byte, 0, len(jpg)+len(icc)*1024)
	out = append(out, jpg[:2]...)
	for _, seg := range icc {
		out = append(out, seg...)
	}
	return append(out, jpg[2:]...)
}

// orient turns and flips an image the way EXIF orientation o says to show
// it.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2: // mirrored
				dx, dy = w-1-x, y
			case 3: // upside down
				dx, dy = w-1-x, h-1-y
			case 4: // upside down, mirrored
				dx, dy = x, h-1-y
			case 5: // mirrored, turned
				dx, dy = y, x
			case 6: // turned clockwise
				dx, dy = h-1-y, x
			case 7: // mirrored, turned clockwise
				dx, dy = h-1-y, w-1-x
			case 8: // turned counterclockwise
				dx, dy = y, w-1-x
			}
			si := src.PixOffset(x, y)
			di := dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}
