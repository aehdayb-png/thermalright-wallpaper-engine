package engine

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"
	"lcdlite/internal/config"
	"lcdlite/internal/img"
	"lcdlite/internal/sysinfo"
)

func WidgetTexts(ws []config.Widget, st sysinfo.Stats, now time.Time) []string {
	out := make([]string, len(ws))
	pct := func(label string, v float64) string {
		if v < 0 {
			return label + " --"
		}
		return fmt.Sprintf("%s %d%%", label, int(v+0.5))
	}
	label := func(w config.Widget, def string) string {
		if strings.TrimSpace(w.Text) != "" {
			return w.Text
		}
		return def
	}
	for i, w := range ws {
		switch w.Kind {
		case "clock":
			f := w.Format
			if f == "" {
				f = "15:04"
			}
			out[i] = now.Format(f)
		case "date":
			f := w.Format
			if f == "" {
				f = "Mon 2 Jan"
			}
			out[i] = now.Format(f)
		case "cpu":
			out[i] = pct(label(w, "CPU"), st.CPU)
		case "ram":
			out[i] = pct(label(w, "RAM"), st.RAM)
		case "gpu":
			out[i] = pct(label(w, "GPU"), st.GPU)
		case "gputemp":
			if st.GPUTemp < 0 {
				out[i] = label(w, "GPU") + " --"
			} else {
				out[i] = fmt.Sprintf("%s %d°C", label(w, "GPU"), int(st.GPUTemp+0.5))
			}
		default:
			out[i] = w.Text
		}
	}
	return out
}

// DrawWidgets paints the texts onto a logical-size frame.
func DrawWidgets(frame *image.RGBA, ws []config.Widget, texts []string, lw, lh int) {
	for i, w := range ws {
		if texts[i] == "" {
			continue
		}
		px := int(w.Size / 100 * float64(lh))
		if px < 8 {
			px = 8
		}
		tw := img.TextWidth(texts[i], px)
		th := img.TextHeight(px)
		x := int(w.X * float64(lw))
		switch w.Align {
		case "center":
			x -= tw / 2
		case "right":
			x -= tw
		}
		y := int(w.Y*float64(lh)) - th/2
		c, ok := img.ParseColor(w.Color)
		if !ok {
			c = color.RGBA{255, 255, 255, 255}
		}
		img.DrawText(frame, texts[i], x, y, px, c, w.Shadow)
	}
}
