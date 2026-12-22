package img

import (
	"image"
	"image/color"
	"unicode"
)

var bitmapFont = map[rune][7]byte{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'A': {14, 17, 17, 31, 17, 17, 17}, 'B': {30, 17, 17, 30, 17, 17, 30},
	'C': {14, 17, 16, 16, 16, 17, 14}, 'D': {30, 17, 17, 17, 17, 17, 30},
	'E': {31, 16, 16, 30, 16, 16, 31}, 'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15}, 'H': {17, 17, 17, 31, 17, 17, 17},
	'I': {31, 4, 4, 4, 4, 4, 31}, 'J': {7, 2, 2, 2, 18, 18, 12},
	'K': {17, 18, 20, 24, 20, 18, 17}, 'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 21, 17, 17, 17}, 'N': {17, 25, 25, 21, 19, 19, 17},
	'O': {14, 17, 17, 17, 17, 17, 14}, 'P': {30, 17, 17, 30, 16, 16, 16},
	'Q': {14, 17, 17, 17, 21, 18, 13}, 'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30}, 'T': {31, 4, 4, 4, 4, 4, 4},
	'U': {17, 17, 17, 17, 17, 17, 14}, 'V': {17, 17, 17, 17, 17, 10, 4},
	'W': {17, 17, 17, 21, 21, 21, 10}, 'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4}, 'Z': {31, 1, 2, 4, 8, 16, 31},
	'0': {14, 17, 19, 21, 25, 17, 14}, '1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 2, 4, 8, 31}, '3': {30, 1, 1, 14, 1, 1, 30},
	'4': {2, 6, 10, 18, 31, 2, 2}, '5': {31, 16, 16, 30, 1, 1, 30},
	'6': {14, 16, 16, 30, 17, 17, 14}, '7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14}, '9': {14, 17, 17, 15, 1, 1, 14},
	':': {0, 4, 4, 0, 4, 4, 0}, ';': {0, 4, 4, 0, 4, 4, 8},
	'.': {0, 0, 0, 0, 0, 12, 12}, ',': {0, 0, 0, 0, 4, 4, 8},
	'-': {0, 0, 0, 31, 0, 0, 0}, '_': {0, 0, 0, 0, 0, 0, 31},
	'+': {0, 4, 4, 31, 4, 4, 0}, '/': {1, 2, 2, 4, 8, 8, 16},
	'\\': {16, 8, 8, 4, 2, 2, 1}, '(': {2, 4, 8, 8, 8, 4, 2},
	')': {8, 4, 2, 2, 2, 4, 8}, '[': {14, 8, 8, 8, 8, 8, 14},
	']': {14, 2, 2, 2, 2, 2, 14}, '!': {4, 4, 4, 4, 4, 0, 4},
	'?': {14, 17, 1, 2, 4, 0, 4}, '%': {17, 2, 4, 8, 17, 0, 0},
	'#': {10, 31, 10, 10, 31, 10, 0}, '=': {0, 31, 0, 31, 0, 0, 0},
	'\'': {4, 4, 8, 0, 0, 0, 0}, '"': {10, 10, 20, 0, 0, 0, 0},
}

func glyphForRune(r rune) [7]byte {
	r = unicode.ToUpper(r)
	if r == '°' {
		r = 'O'
	}
	if g, ok := bitmapFont[r]; ok {
		return g
	}
	return bitmapFont['?']
}

func fontScale(px int) int {
	if px < 7 {
		return 1
	}
	return px / 7
}

func TextWidth(s string, px int) int {
	return len([]rune(s)) * 6 * fontScale(px)
}

func TextHeight(px int) int {
	return 7 * fontScale(px)
}

func DrawText(dst *image.RGBA, s string, x, y, px int, c color.RGBA, shadow bool) {
	scale := fontScale(px)
	if shadow {
		off := scale
		drawRun(dst, s, x+off, y+off, scale, color.RGBA{A: 150})
	}
	drawRun(dst, s, x, y, scale, c)
}

func drawRun(dst *image.RGBA, s string, x, y, scale int, c color.RGBA) {
	for _, r := range s {
		rows := glyphForRune(r)
		for row, bits := range rows {
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				for dy := 0; dy < scale; dy++ {
					py := y + row*scale + dy
					if py < dst.Rect.Min.Y || py >= dst.Rect.Max.Y {
						continue
					}
					for dx := 0; dx < scale; dx++ {
						px := x + col*scale + dx
						if px < dst.Rect.Min.X || px >= dst.Rect.Max.X {
							continue
						}
						o := py*dst.Stride + px*4
						a := int(c.A)
						if a == 255 {
							dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = c.R, c.G, c.B, 255
						} else if a > 0 {
							dst.Pix[o] = uint8((int(dst.Pix[o])*(255-a) + int(c.R)*a) / 255)
							dst.Pix[o+1] = uint8((int(dst.Pix[o+1])*(255-a) + int(c.G)*a) / 255)
							dst.Pix[o+2] = uint8((int(dst.Pix[o+2])*(255-a) + int(c.B)*a) / 255)
						}
					}
				}
			}
		}
		x += 6 * scale
	}
}
