package rgb

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
)

// SampleJPEG returns the most common coarse RGB color in a JPEG frame.
// It samples a small grid after decoding and is intended to run at low
// frequency in an optional worker, never in the LCD frame-send path.
func SampleJPEG(data []byte) (uint8, uint8, uint8, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, 0, 0, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return 0, 0, 0, errors.New("empty JPEG frame")
	}
	const cols, rows = 32, 18
	type bucket struct {
		count int
		r, g, b int
	}
	hist := make(map[uint16]*bucket, 128)
	for gy := 0; gy < rows; gy++ {
		y := bounds.Min.Y + (gy*2+1)*h/(rows*2)
		for gx := 0; gx < cols; gx++ {
			x := bounds.Min.X + (gx*2+1)*w/(cols*2)
			r16, g16, b16, _ := img.At(x, y).RGBA()
			r, g, b := int(r16>>8), int(g16>>8), int(b16>>8)
			key := uint16((r>>3)<<10 | (g>>3)<<5 | (b>>3))
			v := hist[key]
			if v == nil { v = &bucket{}; hist[key] = v }
			v.count++; v.r += r; v.g += g; v.b += b
		}
	}
	var best *bucket
	var bestKey uint16
	for key, v := range hist {
		// Break equal-count ties by bucket key so identical frames always
		// produce the same color (Go map iteration order is randomized).
		if best == nil || v.count > best.count || (v.count == best.count && key < bestKey) {
			best, bestKey = v, key
		}
	}
	if best == nil { return 0,0,0,errors.New("empty JPEG frame") }
	n := best.count
	return uint8(best.r/n), uint8(best.g/n), uint8(best.b/n), nil
}


// PaletteSampler accumulates a small spatial sample from representative
// wallpaper frames. It produces one stable color grade for the whole animation,
// rather than following every frame while the GIF plays.
type PaletteSampler struct {
	buckets map[uint16]*paletteBucket
}

type paletteBucket struct {
	count int
	r, g, b int
}

// Add samples a 32x18 grid from an image and adds it to the overall palette.
// Four-bit RGB buckets group nearby shades so small frame-to-frame changes do
// not make the selected color jump between nearly identical colors.
func (s *PaletteSampler) Add(im image.Image) {
	if s == nil || im == nil {
		return
	}
	bounds := im.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if s.buckets == nil {
		s.buckets = make(map[uint16]*paletteBucket, 256)
	}
	const cols, rows = 32, 18
	for gy := 0; gy < rows; gy++ {
		y := bounds.Min.Y + (gy*2+1)*h/(rows*2)
		for gx := 0; gx < cols; gx++ {
			x := bounds.Min.X + (gx*2+1)*w/(cols*2)
			r16, g16, b16, _ := im.At(x, y).RGBA()
			r, g, b := int(r16>>8), int(g16>>8), int(b16>>8)
			key := uint16((r>>4)<<8 | (g>>4)<<4 | (b>>4))
			bucket := s.buckets[key]
			if bucket == nil {
				bucket = &paletteBucket{}
				s.buckets[key] = bucket
			}
			bucket.count++
			bucket.r += r
			bucket.g += g
			bucket.b += b
		}
	}
}

// Color returns the average color of the most common coarse palette bucket.
// Ties are broken by key so the result is stable across runs.
func (s *PaletteSampler) Color() ([3]uint8, bool) {
	var out [3]uint8
	if s == nil || len(s.buckets) == 0 {
		return out, false
	}
	var best *paletteBucket
	var bestKey uint16
	for key, bucket := range s.buckets {
		if best == nil || bucket.count > best.count ||
			(bucket.count == best.count && key < bestKey) {
			best, bestKey = bucket, key
		}
	}
	if best == nil || best.count == 0 {
		return out, false
	}
	out[0] = uint8(best.r / best.count)
	out[1] = uint8(best.g / best.count)
	out[2] = uint8(best.b / best.count)
	return out, true
}
