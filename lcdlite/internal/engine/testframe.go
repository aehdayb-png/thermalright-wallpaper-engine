package engine

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"lcdlite/internal/img"
	"lcdlite/internal/proto"
)

// TestFrame draws colour bars, a border, diagonals and corner markers: it shows
// at a glance whether size, orientation and colours are right.
func TestFrame(w, h int) ([]byte, error) {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	bars := []color.RGBA{{255, 255, 255, 255}, {255, 255, 0, 255}, {0, 255, 255, 255}, {0, 255, 0, 255}, {255, 0, 255, 255}, {255, 0, 0, 255}, {0, 0, 255, 255}, {0, 0, 0, 255}}
	for i, c := range bars {
		draw.Draw(im, image.Rect(i*w/8, 0, (i+1)*w/8, h*3/5), image.NewUniform(c), image.Point{}, draw.Src)
	}
	for x := 0; x < w; x++ { // grey ramp
		g := uint8(x * 255 / w)
		draw.Draw(im, image.Rect(x, h*3/5, x+1, h), image.NewUniform(color.RGBA{g, g, g, 255}), image.Point{}, draw.Src)
	}
	line := func(x0, y0, x1, y1 int) {
		steps := max(abs(x1-x0), abs(y1-y0))
		for i := 0; i <= steps; i++ {
			x, y := x0+(x1-x0)*i/steps, y0+(y1-y0)*i/steps
			for d := -2; d <= 2; d++ {
				if x+d >= 0 && x+d < w {
					im.SetRGBA(x+d, y, color.RGBA{255, 128, 0, 255})
				}
			}
		}
	}
	line(0, 0, w-1, h-1)
	line(w-1, 0, 0, h-1)
	for i := 0; i < 6; i++ { // border
		draw.Draw(im, image.Rect(0, i, w, i+1), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(im, image.Rect(0, h-1-i, w, h-i), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(im, image.Rect(i, 0, i+1, h), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(im, image.Rect(w-1-i, 0, w-i, h), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	px := h / 8
	img.DrawText(im, "TOP-LEFT", 20, 16, px/2, color.RGBA{0, 0, 0, 255}, false)
	label := fmt.Sprintf("LCD Lite test  %dx%d", w, h)
	img.DrawText(im, label, (w-img.TextWidth(label, px))/2, h*3/5+h/12, px, color.RGBA{255, 255, 255, 255}, true)
	return img.EncodeJPEG(im, proto.MaxPayload)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
