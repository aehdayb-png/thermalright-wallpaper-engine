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

func TestBlendColorSmoothsAndClampsAlpha(t *testing.T) {
	previous := [3]uint8{0, 100, 200}
	next := [3]uint8{200, 100, 0}
	got := BlendColor(previous, next, 0.25)
	want := [3]uint8{50, 100, 150}
	if got != want {
		t.Fatalf("BlendColor = %v, want %v", got, want)
	}
	if got := BlendColor(previous, next, -1); got != previous {
		t.Fatalf("negative alpha should preserve previous color, got %v", got)
	}
	if got := BlendColor(previous, next, 2); got != next {
		t.Fatalf("alpha above one should use next color, got %v", got)
	}
}
