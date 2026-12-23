package rgb

import (
	"fmt"
	"math"
)

// BlendColor eases from the previous sampled color toward the next one.
// Alpha is clamped to [0,1]; 0 keeps the previous color and 1 uses next.
func BlendColor(previous, next [3]uint8, alpha float64) [3]uint8 {
	if alpha < 0 {
		alpha = 0
	}
	if alpha > 1 {
		alpha = 1
	}
	var out [3]uint8
	for i := range out {
		value := float64(previous[i])*(1-alpha) + float64(next[i])*alpha
		out[i] = uint8(math.Round(value))
	}
	return out
}

// ColorHex formats an RGB triplet as a CSS hex color.
func ColorHex(color [3]uint8) string {
	return fmt.Sprintf("#%02x%02x%02x", color[0], color[1], color[2])
}
