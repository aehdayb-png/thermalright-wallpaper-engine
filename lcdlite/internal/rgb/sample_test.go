package rgb

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestSampleJPEGFindsDominantColor(t *testing.T) {
	im:=image.NewRGBA(image.Rect(0,0,320,180))
	for y:=0;y<180;y++ { for x:=0;x<320;x++ {
		im.Set(x,y,color.RGBA{R:240,G:24,B:18,A:255})
	} }
	var b bytes.Buffer
	if err:=jpeg.Encode(&b,im,&jpeg.Options{Quality:90});err!=nil{t.Fatal(err)}
	r,g,bl,err:=SampleJPEG(b.Bytes())
	if err!=nil{t.Fatal(err)}
	if r<220||g>45||bl>40 {t.Fatalf("sampled unexpected color #%02x%02x%02x",r,g,bl)}
}

func TestSampleJPEGRejectsInvalidInput(t *testing.T) {
	if _,_,_,err:=SampleJPEG([]byte("not jpeg"));err==nil {t.Fatal("expected decode error")}
}


func TestSampleJPEGIsDeterministicForEqualColorRegions(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			if x < 160 {
				im.Set(x, y, color.RGBA{R: 240, G: 20, B: 20, A: 255})
			} else {
				im.Set(x, y, color.RGBA{R: 20, G: 20, B: 240, A: 255})
			}
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	var first [3]uint8
	for i := 0; i < 20; i++ {
		r, g, bl, err := SampleJPEG(b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		got := [3]uint8{r, g, bl}
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("sample changed for identical frame: first=%v got=%v", first, got)
		}
	}
}

func TestPaletteSamplerFindsStableDominantGrade(t *testing.T) {
	sampler := &PaletteSampler{}
	for frame := 0; frame < 8; frame++ {
		im := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				// The broad purple grade covers most of the wallpaper;
				// a small bright accent should not control the lighting.
				if x < 288 {
					im.Set(x, y, color.RGBA{R: 112, G: 46 + uint8(frame%3), B: 174, A: 255})
				} else {
					im.Set(x, y, color.RGBA{R: 255, G: 220, B: 20, A: 255})
				}
			}
		}
		sampler.Add(im)
	}
	got, ok := sampler.Color()
	if !ok {
		t.Fatal("expected a representative palette color")
	}
	if got[0] < 90 || got[0] > 130 || got[1] < 30 || got[1] > 70 || got[2] < 150 || got[2] > 195 {
		t.Fatalf("palette color %v does not reflect the dominant purple grade", got)
	}
}

func TestPaletteSamplerEmptyInput(t *testing.T) {
	if _, ok := (&PaletteSampler{}).Color(); ok {
		t.Fatal("empty palette sampler should not return a color")
	}
}


func TestPaletteSamplerIgnoresNearBlackBackground(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			if x < 288 {
				im.SetRGBA(x, y, color.RGBA{R: 2, G: 2, B: 4, A: 255})
			} else {
				im.SetRGBA(x, y, color.RGBA{R: 28, G: 92, B: 210, A: 255})
			}
		}
	}
	sampler := &PaletteSampler{}
	sampler.Add(im)
	got, ok := sampler.Color()
	if !ok {
		t.Fatal("expected visible blue color despite the dark background")
	}
	if got[2] < 150 || got[0] > 90 || got[1] > 130 {
		t.Fatalf("dark background overpowered the blue subject: #%02x%02x%02x", got[0], got[1], got[2])
	}
}

func TestPaletteSamplerKeepsNeutralGradeWhenAccentIsSmall(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			if x < 288 {
				im.SetRGBA(x, y, color.RGBA{R: 160, G: 160, B: 160, A: 255})
			} else {
				im.SetRGBA(x, y, color.RGBA{R: 255, G: 28, B: 18, A: 255})
			}
		}
	}
	sampler := &PaletteSampler{}
	sampler.Add(im)
	got, ok := sampler.Color()
	if !ok {
		t.Fatal("expected a neutral palette color")
	}
	maxChannel := max(int(got[0]), max(int(got[1]), int(got[2])))
	minChannel := min(int(got[0]), min(int(got[1]), int(got[2])))
	if maxChannel-minChannel > 8 {
		t.Fatalf("small red accent overpowered the neutral overall grade: #%02x%02x%02x", got[0], got[1], got[2])
	}
}

func TestPaletteSamplerGroupsShadesByPerceptualHue(t *testing.T) {
	colors := []color.RGBA{
		{R: 18, G: 51, B: 102, A: 255},
		{R: 45, G: 90, B: 160, A: 255},
		{R: 100, G: 150, B: 220, A: 255},
	}
	sampler := &PaletteSampler{}
	for _, shade := range colors {
		im := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				im.SetRGBA(x, y, shade)
			}
		}
		sampler.Add(im)
	}
	got, ok := sampler.Color()
	if !ok {
		t.Fatal("expected a blue palette")
	}
	if got[2] <= got[0] || got[2] <= got[1] {
		t.Fatalf("light/dark blue shades did not combine into a blue palette: #%02x%02x%02x", got[0], got[1], got[2])
	}
	if got[2] < 90 || got[2] > 220 {
		t.Fatalf("unexpected averaged blue lightness: #%02x%02x%02x", got[0], got[1], got[2])
	}
}

func TestOKLabRoundTripsPrimaryAndRepresentativeColors(t *testing.T) {
	cases := [][3]uint8{
		{255, 0, 0}, {0, 255, 0}, {0, 0, 255},
		{128, 128, 128}, {13, 127, 127}, {112, 46, 174},
	}
	for _, input := range cases {
		lab := srgbToOKLab(float64(input[0])/255, float64(input[1])/255, float64(input[2])/255)
		got := oklabToSRGB(lab)
		for channel := range input {
			delta := int(got[channel]) - int(input[channel])
			if delta < -2 || delta > 2 {
				t.Fatalf("OKLab round trip %v produced %v", input, got)
			}
		}
	}
}

func TestPaletteSamplerReturnsStableBlackForAllNearBlackSamples(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i+3] = 255
	}
	sampler := &PaletteSampler{}
	sampler.Add(im)
	got, ok := sampler.Color()
	if !ok || got != ([3]uint8{}) {
		t.Fatalf("all-near-black GIF should produce a stable black palette, got %v (valid=%v)", got, ok)
	}
}


func TestPaletteSamplerMergesAdjacentHueSectors(t *testing.T) {
	sampler := &PaletteSampler{}
	for _, shade := range []color.RGBA{
		{R: 255, G: 0, B: 0, A: 255},
		{R: 255, G: 100, B: 0, A: 255},
	} {
		im := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				im.SetRGBA(x, y, shade)
			}
		}
		sampler.Add(im)
	}
	got, ok := sampler.Color()
	if !ok {
		t.Fatal("expected a red-orange palette")
	}
	if got[0] < 200 || got[1] < 5 || got[1] > 100 || got[2] > 35 {
		t.Fatalf("adjacent red hues were not combined smoothly: #%02x%02x%02x", got[0], got[1], got[2])
	}
}
