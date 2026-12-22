package img

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
)

// Rotate returns img rotated clockwise by deg (0/90/180/270). deg==0 returns img itself.
func Rotate(src *image.RGBA, deg int) *image.RGBA {
	deg = ((deg % 360) + 360) % 360
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	switch deg {
	case 90:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		parallel(h, func(lo, hi int) {
			for y := lo; y < hi; y++ {
				for x := 0; x < w; x++ {
					s := y*src.Stride + x*4
					d := x*dst.Stride + (h-1-y)*4
					copy(dst.Pix[d:d+4], src.Pix[s:s+4])
				}
			}
		})
		return dst
	case 180:
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		parallel(h, func(lo, hi int) {
			for y := lo; y < hi; y++ {
				for x := 0; x < w; x++ {
					s := y*src.Stride + x*4
					d := (h-1-y)*dst.Stride + (w-1-x)*4
					copy(dst.Pix[d:d+4], src.Pix[s:s+4])
				}
			}
		})
		return dst
	case 270:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		parallel(h, func(lo, hi int) {
			for y := lo; y < hi; y++ {
				for x := 0; x < w; x++ {
					s := y*src.Stride + x*4
					d := (w-1-x)*dst.Stride + y*4
					copy(dst.Pix[d:d+4], src.Pix[s:s+4])
				}
			}
		})
		return dst
	}
	return src
}

// Dim scales brightness in place (pct 0..100).
func Dim(im *image.RGBA, pct int) {
	if pct >= 100 {
		return
	}
	if pct < 0 {
		pct = 0
	}
	var lut [256]uint8
	for i := range lut {
		lut[i] = uint8(i * pct / 100)
	}
	parallel(im.Bounds().Dy(), func(lo, hi int) {
		for y := lo; y < hi; y++ {
			row := im.Pix[y*im.Stride : y*im.Stride+im.Bounds().Dx()*4]
			for i := 0; i < len(row); i += 4 {
				row[i], row[i+1], row[i+2] = lut[row[i]], lut[row[i+1]], lut[row[i+2]]
			}
		}
	})
}

// Clone copies an RGBA image.
func Clone(src *image.RGBA) *image.RGBA {
	d := image.NewRGBA(src.Bounds())
	copy(d.Pix, src.Pix)
	return d
}

var qualities = []int{90, 82, 74, 66, 58, 50, 42, 34, 26, 18}

// EncodeJPEG encodes im, lowering quality until the result fits maxBytes.
func EncodeJPEG(im image.Image, maxBytes int) ([]byte, error) {
	var buf bytes.Buffer
	for _, q := range qualities {
		buf.Reset()
		if err := jpeg.Encode(&buf, im, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= maxBytes {
			return append([]byte(nil), buf.Bytes()...), nil
		}
	}
	return nil, errors.New("image too complex to fit the device frame limit even at lowest quality")
}
