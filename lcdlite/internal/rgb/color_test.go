package rgb

import "testing"

func TestColorHex(t *testing.T) {
	if got := ColorHex([3]uint8{12, 34, 56}); got != "#0c2238" {
		t.Fatalf("ColorHex = %q", got)
	}
}

func TestBlendColorSmoothsAndClampsAlpha(t *testing.T) {
	previous := [3]uint8{0, 100, 200}
	next := [3]uint8{200, 100, 0}
	if got, want := BlendColor(previous, next, 0.25), [3]uint8{50, 100, 150}; got != want {
		t.Fatalf("BlendColor = %v, want %v", got, want)
	}
	if got := BlendColor(previous, next, -1); got != previous {
		t.Fatalf("negative alpha should preserve previous color, got %v", got)
	}
	if got := BlendColor(previous, next, 2); got != next {
		t.Fatalf("alpha above one should use next color, got %v", got)
	}
}
