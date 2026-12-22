package img

import (
	"image"
	"image/draw"
	"math"
)

// Fit describes how a source image is placed on the canvas.
type Fit struct {
	Mode string  // "fill" (cover, crop), "fit" (contain), "stretch"
	Zoom float64 // >=1, fill mode only
	OffX float64 // -1..1, fill mode pan
	OffY float64
	BG   string // fit mode background: "blur" or "#RRGGBB"
}

// Compose renders src onto a w x h canvas according to f.
func Compose(src *image.RGBA, w, h int, f Fit) *image.RGBA {
	sw, sh := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	if f.Zoom < 1 {
		f.Zoom = 1
	}
	switch f.Mode {
	case "stretch":
		return Resample(src, src.Bounds(), w, h)
	case "fit":
		sc := math.Min(float64(w)/sw, float64(h)/sh)
		dw, dh := int(math.Round(sw*sc)), int(math.Round(sh*sc))
		if dw < 1 {
			dw = 1
		}
		if dh < 1 {
			dh = 1
		}
		canvas := background(src, w, h, f.BG)
		small := Resample(src, src.Bounds(), dw, dh)
		draw.Draw(canvas, image.Rect((w-dw)/2, (h-dh)/2, (w-dw)/2+dw, (h-dh)/2+dh), small, image.Point{}, draw.Src)
		return canvas
	default: // fill
		sc := math.Max(float64(w)/sw, float64(h)/sh) * f.Zoom
		vw, vh := float64(w)/sc, float64(h)/sc
		cx := sw/2 + clampF(f.OffX, -1, 1)*(sw-vw)/2
		cy := sh/2 + clampF(f.OffY, -1, 1)*(sh-vh)/2
		x0 := int(math.Round(cx - vw/2))
		y0 := int(math.Round(cy - vh/2))
		r := image.Rect(x0, y0, x0+int(math.Round(vw)), y0+int(math.Round(vh)))
		return Resample(src, r, w, h)
	}
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func background(src *image.RGBA, w, h int, bg string) *image.RGBA {
	if c, ok := ParseColor(bg); ok {
		cv := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(cv, cv.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		return cv
	}
	// blurred, darkened cover of the same picture
	sw, sh := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	sc := math.Max(float64(w)/sw, float64(h)/sh)
	vw, vh := sw/sc, sh/sc
	x0, y0 := int((sw-vw)/2), int((sh-vh)/2)
	sm := Resample(src, image.Rect(x0, y0, x0+int(vw), y0+int(vh)), w/24+1, h/24+1)
	boxBlur(sm, 2)
	boxBlur(sm, 2)
	out := Resample(sm, sm.Bounds(), w, h)
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i] = out.Pix[i] * 11 / 20
		out.Pix[i+1] = out.Pix[i+1] * 11 / 20
		out.Pix[i+2] = out.Pix[i+2] * 11 / 20
	}
	return out
}

func boxBlur(im *image.RGBA, r int) {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	tmp := make([]uint8, len(im.Pix))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var s [3]int
			n := 0
			for k := -r; k <= r; k++ {
				xx := x + k
				if xx < 0 || xx >= w {
					continue
				}
				p := y*im.Stride + xx*4
				s[0] += int(im.Pix[p])
				s[1] += int(im.Pix[p+1])
				s[2] += int(im.Pix[p+2])
				n++
			}
			o := y*w*4 + x*4
			tmp[o], tmp[o+1], tmp[o+2], tmp[o+3] = uint8(s[0]/n), uint8(s[1]/n), uint8(s[2]/n), 255
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var s [3]int
			n := 0
			for k := -r; k <= r; k++ {
				yy := y + k
				if yy < 0 || yy >= h {
					continue
				}
				p := yy*w*4 + x*4
				s[0] += int(tmp[p])
				s[1] += int(tmp[p+1])
				s[2] += int(tmp[p+2])
				n++
			}
			o := y*im.Stride + x*4
			im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = uint8(s[0]/n), uint8(s[1]/n), uint8(s[2]/n), 255
		}
	}
}
