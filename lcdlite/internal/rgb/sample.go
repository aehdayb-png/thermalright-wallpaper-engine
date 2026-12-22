package rgb

import (
	"bytes"
	"image/jpeg"
	"sort"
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
		return 0, 0, 0, jpeg.ErrFormat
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
	keys := make([]int, 0, len(hist))
	for k := range hist { keys = append(keys, int(k)) }
	sort.Slice(keys, func(i,j int) bool { return hist[uint16(keys[i])].count > hist[uint16(keys[j])].count })
	if len(keys)==0 { return 0,0,0,jpeg.ErrFormat }
	best := hist[uint16(keys[0])]
	n := best.count
	return uint8(best.r/n), uint8(best.g/n), uint8(best.b/n), nil
}
