package img

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func solid(w, h int, c color.RGBA) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return im
}

func TestResampleKeepsColour(t *testing.T) {
	src := solid(1000, 500, color.RGBA{200, 100, 50, 255})
	for _, d := range [][2]int{{2400, 1080}, {100, 50}, {1000, 500}, {7, 3}} {
		out := Resample(src, src.Bounds(), d[0], d[1])
		for _, p := range [][2]int{{0, 0}, {d[0] - 1, d[1] - 1}, {d[0] / 2, d[1] / 2}} {
			c := out.RGBAAt(p[0], p[1])
			if abs(int(c.R)-200) > 1 || abs(int(c.G)-100) > 1 || abs(int(c.B)-50) > 1 {
				t.Fatalf("%v at %v: %v", d, p, c)
			}
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestComposeSizesAndRotate(t *testing.T) {
	src := solid(3000, 2000, color.RGBA{10, 20, 30, 255})
	for _, m := range []string{"fill", "fit", "stretch"} {
		out := Compose(src, 2400, 1080, Fit{Mode: m, Zoom: 1.5, OffX: 1, OffY: -1, BG: "blur"})
		if out.Bounds().Dx() != 2400 || out.Bounds().Dy() != 1080 {
			t.Fatalf("%s size %v", m, out.Bounds())
		}
	}
	r := Rotate(solid(30, 10, color.RGBA{1, 2, 3, 255}), 90)
	if r.Bounds().Dx() != 10 || r.Bounds().Dy() != 30 {
		t.Fatal("rotate 90 dims")
	}
	im := solid(4, 2, color.RGBA{0, 0, 0, 255})
	im.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	r = Rotate(im, 90)
	if r.RGBAAt(1, 0).R != 255 { t.Fatal("rotate 90 orientation") }
	r = Rotate(im, 180)
	if r.RGBAAt(3, 1).R != 255 { t.Fatal("rotate 180 orientation") }
	r = Rotate(im, 270)
	if r.RGBAAt(0, 3).R != 255 { t.Fatal("rotate 270 orientation") }
}

func TestTextAndJPEG(t *testing.T) {
	im := solid(600, 200, color.RGBA{0, 0, 0, 255})
	DrawText(im, "CPU 42% 12:34", 10, 10, 60, color.RGBA{255, 255, 255, 255}, true)
	lit := 0
	for i := 0; i < len(im.Pix); i += 4 { if im.Pix[i] > 128 { lit++ } }
	if lit < 500 { t.Fatalf("text not drawn (%d lit px)", lit) }
	if TextWidth("CPU 42%", 60) < 100 { t.Fatal("width") }
	b, err := EncodeJPEG(im, 100000)
	if err != nil || len(b) < 100 || b[0] != 0xFF || b[1] != 0xD8 { t.Fatal("jpeg", err) }
}
