// Package img holds the pixel pipeline: decode -> fit -> overlay -> rotate -> dim -> JPEG.
// Pure standard library; resampling is separable and multi-core.
package img

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"runtime"
	"sync"
)

func ToRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch src.(type) {
	case *image.NRGBA, *image.RGBA64, *image.NRGBA64, *image.Paletted, *image.Alpha, *image.Gray16:
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	default:
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	}
	return dst
}

func parallel(n int, fn func(lo, hi int)) {
	w := runtime.GOMAXPROCS(0)
	if w > n {
		w = n
	}
	if w < 1 {
		w = 1
	}
	var wg sync.WaitGroup
	step := (n + w - 1) / w
	for lo := 0; lo < n; lo += step {
		hi := lo + step
		if hi > n {
			hi = n
		}
		wg.Add(1)
		go func(lo, hi int) { defer wg.Done(); fn(lo, hi) }(lo, hi)
	}
	wg.Wait()
}

type taps struct {
	first []int
	w     [][]float32
}

// makeTaps builds triangle-filter weights mapping [s0, s0+sl) onto dl outputs.
func makeTaps(s0, sl float64, dl, max int) taps {
	scale := sl / float64(dl)
	radius := math.Max(1, scale)
	t := taps{first: make([]int, dl), w: make([][]float32, dl)}
	for i := 0; i < dl; i++ {
		c := s0 + (float64(i)+0.5)*scale
		lo := int(math.Floor(c - radius))
		hi := int(math.Ceil(c + radius))
		ws := make([]float32, 0, hi-lo+1)
		var sum float64
		first := lo
		for x := lo; x <= hi; x++ {
			d := math.Abs(float64(x)+0.5-c) / radius
			wt := 1 - d
			if wt < 0 {
				wt = 0
			}
			ws = append(ws, float32(wt))
			sum += wt
		}
		if sum == 0 {
			ws, sum, first = []float32{1}, 1, int(c)
		}
		// fold taps that fall outside [0,max) onto the nearest edge pixel
		cf := first
		if cf < 0 {
			skip := -cf
			if skip >= len(ws) {
				skip = len(ws) - 1
			}
			var acc float32
			for k := 0; k < skip; k++ {
				acc += ws[k]
			}
			ws = ws[skip:]
			ws[0] += acc
			cf = 0
		}
		if cf+len(ws) > max {
			over := cf + len(ws) - max
			if over >= len(ws) {
				over = len(ws) - 1
			}
			var acc float32
			for k := len(ws) - over; k < len(ws); k++ {
				acc += ws[k]
			}
			ws = ws[:len(ws)-over]
			ws[len(ws)-1] += acc
			if cf+len(ws) > max {
				cf = max - len(ws)
				if cf < 0 {
					cf = 0
				}
			}
		}
		var s float32
		for _, v := range ws {
			s += v
		}
		for k := range ws {
			ws[k] /= s
		}
		t.first[i], t.w[i] = cf, ws
	}
	return t
}

// Resample scales the sub-rectangle sr of src to dw x dh with a triangle (bilinear/area) filter.
func Resample(src *image.RGBA, sr image.Rectangle, dw, dh int) *image.RGBA {
	sr = sr.Intersect(src.Bounds())
	sw, sh := sr.Dx(), sr.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return dst
	}
	hx := makeTaps(float64(sr.Min.X), float64(sw), dw, src.Bounds().Dx())
	vy := makeTaps(float64(sr.Min.Y), float64(sh), dh, src.Bounds().Dy())
	// rows of src needed by the vertical pass
	y0, y1 := src.Bounds().Dy(), 0
	for i := 0; i < dh; i++ {
		if vy.first[i] < y0 {
			y0 = vy.first[i]
		}
		if e := vy.first[i] + len(vy.w[i]); e > y1 {
			y1 = e
		}
	}
	rows := y1 - y0
	mid := make([]uint8, rows*dw*4)
	parallel(rows, func(lo, hi int) {
		for r := lo; r < hi; r++ {
			srow := src.Pix[(y0+r)*src.Stride : (y0+r)*src.Stride+src.Stride]
			orow := mid[r*dw*4:]
			for x := 0; x < dw; x++ {
				var a0, a1, a2 float32
				f := hx.first[x]
				for k, w := range hx.w[x] {
					p := (f + k) * 4
					a0 += w * float32(srow[p])
					a1 += w * float32(srow[p+1])
					a2 += w * float32(srow[p+2])
				}
				o := x * 4
				orow[o], orow[o+1], orow[o+2], orow[o+3] = clamp8(a0), clamp8(a1), clamp8(a2), 255
			}
		}
	})
	parallel(dh, func(lo, hi int) {
		for y := lo; y < hi; y++ {
			f := vy.first[y] - y0
			ws := vy.w[y]
			orow := dst.Pix[y*dst.Stride:]
			for x := 0; x < dw; x++ {
				var a0, a1, a2 float32
				for k, w := range ws {
					p := ((f+k)*dw + x) * 4
					a0 += w * float32(mid[p])
					a1 += w * float32(mid[p+1])
					a2 += w * float32(mid[p+2])
				}
				o := x * 4
				orow[o], orow[o+1], orow[o+2], orow[o+3] = clamp8(a0), clamp8(a1), clamp8(a2), 255
			}
		}
	})
	return dst
}

func clamp8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// Fit describes how a source image is placed on the canvas.
