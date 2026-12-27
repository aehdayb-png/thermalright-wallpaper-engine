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
