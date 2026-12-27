package rgb

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"math"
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
		count    int
		r, g, b  int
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
			if v == nil {
				v = &bucket{}
				hist[key] = v
			}
			v.count++
			v.r += r
			v.g += g
			v.b += b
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
	if best == nil {
		return 0, 0, 0, errors.New("empty JPEG frame")
	}
	n := best.count
	return uint8(best.r / n), uint8(best.g / n), uint8(best.b / n), nil
}

// PaletteSampler estimates the wallpaper's overall color grade from a set of
// representative frames. It groups colors into perceptual OKLab hue families,
// independent of lightness and saturation, then averages the winning family.
 // This keeps related shades together while preventing one RGB cube bucket
// or a large near-black background from deciding the lighting color.
type PaletteSampler struct {
	buckets map[uint16]*paletteBucket
	dark    paletteBucket
}

type paletteBucket struct {
	count    int
	l, a, b  float64
}

const (
	// Very dark pixels contribute little visible color to ambient lighting and
	// otherwise often dominate cinematic scenes with large black backgrounds.
	minPaletteLightness = 0.12

	// Close to 0.025 OKLab chroma, hue becomes unstable and pixels are treated
	// as neutral. The chromatic palette is split into 24 perceptual hue sectors.
	minPaletteChroma = 0.025
	paletteHueBins    = 24
	neutralPaletteKey = uint16(0xFFFF)
)

// Add samples a 32x18 grid from an already fitted wallpaper frame. Samples
// should be added in proportion to frame display duration across the GIF.
// Near-black pixels are ignored; neutral colors remain eligible and can win
// when the overall wallpaper is genuinely gray, white, or monochrome.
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
			r, g, b := float64(r16)/65535, float64(g16)/65535, float64(b16)/65535
			lab := srgbToOKLab(r, g, b)
			if lab[0] < minPaletteLightness {
				s.dark.count++
				s.dark.l += lab[0]
				s.dark.a += lab[1]
				s.dark.b += lab[2]
				continue
			}

			// Group by perceptual hue, not exact RGB or lightness. This lets
			// light and dark shades of the same color family reinforce one
			// another. Neutral pixels share a separate bin.
			key := neutralPaletteKey
			if math.Hypot(lab[1], lab[2]) >= minPaletteChroma {
				hue := math.Atan2(lab[2], lab[1])
				if hue < 0 {
					hue += 2 * math.Pi
				}
				key = uint16(math.Floor(hue / (2 * math.Pi) * paletteHueBins))
				if key >= paletteHueBins {
					key = paletteHueBins - 1
				}
			}
			bucket := s.buckets[key]
			if bucket == nil {
				bucket = &paletteBucket{}
				s.buckets[key] = bucket
			}
			bucket.count++
			bucket.l += lab[0]
			bucket.a += lab[1]
			bucket.b += lab[2]
		}
	}
}

// Color returns the average color of the most common perceptual hue family.
// Ties are broken by key, making the result stable across runs. The returned
// RGB value is converted from OKLab back to sRGB for the hardware controller.
func (s *PaletteSampler) Color() ([3]uint8, bool) {
	var out [3]uint8
	if s == nil {
		return out, false
	}
	if len(s.buckets) == 0 {
		// An all-dark animation still has a stable, meaningful lighting
		// result: black. Do not fall back to tracking its individual frames.
		return out, s.dark.count > 0
	}

	// Neutral pixels get their own family. Otherwise score each hue sector
	// together with its immediate neighbors. The circular window prevents
	// nearly identical hues on opposite sides of a bin boundary from being
	// treated as unrelated colors (including the red hue wrap-around).
	const neutralKey = neutralPaletteKey
	neutral := s.buckets[neutralKey]
	bestCenter := -1
	bestCount := 0
	var best paletteBucket
	for center := 0; center < paletteHueBins; center++ {
		var candidate paletteBucket
		for offset := -1; offset <= 1; offset++ {
			index := (center + offset + paletteHueBins) % paletteHueBins
			bucket := s.buckets[uint16(index)]
			if bucket == nil {
				continue
			}
			candidate.count += bucket.count
			candidate.l += bucket.l
			candidate.a += bucket.a
			candidate.b += bucket.b
		}
		if candidate.count > bestCount {
			bestCenter = center
			bestCount = candidate.count
			best = candidate
		}
	}

	if neutral != nil && neutral.count >= bestCount {
		best = *neutral
	} else if bestCenter < 0 || best.count == 0 {
		return out, false
	}
	n := float64(best.count)
	return oklabToSRGB([3]float64{best.l / n, best.a / n, best.b / n}), true
}

// srgbToOKLab converts gamma-encoded sRGB values (0..1) to perceptual OKLab.
func srgbToOKLab(r, g, b float64) [3]float64 {
	toLinear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b = toLinear(r), toLinear(g), toLinear(b)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

// oklabToSRGB converts perceptual OKLab back to gamma-encoded sRGB, clipping
// only at the final display gamut boundary.
func oklabToSRGB(lab [3]float64) [3]uint8 {
	l := lab[0] + 0.3963377774*lab[1] + 0.2158037573*lab[2]
	m := lab[0] - 0.1055613458*lab[1] - 0.0638541728*lab[2]
	s := lab[0] - 0.0894841775*lab[1] - 1.2914855480*lab[2]
	l, m, s = l*l*l, m*m*m, s*s*s
	r := 4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	g := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	b := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s

	toSRGB8 := func(v float64) uint8 {
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1.0/2.4) - 0.055
		}
		return uint8(math.Round(v * 255))
	}
	return [3]uint8{toSRGB8(r), toSRGB8(g), toSRGB8(b)}
}
