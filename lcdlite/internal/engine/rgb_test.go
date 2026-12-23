package engine

import (
	"strings"
	"testing"

	"lcdlite/internal/rgb"
)

func TestDiscoverNativeSafelyRecoversPanic(t *testing.T) {
	devices, err := discoverNativeSafely(func() ([]rgb.NativeController, error) {
		panic("simulated HID failure")
	})
	if err == nil {
		t.Fatal("expected panic to be converted to an error")
	}
	if !strings.Contains(err.Error(), "simulated HID failure") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("expected no devices after panic, got %d", len(devices))
	}
}

func TestDiscoverNativeSafelyReturnsResults(t *testing.T) {
	want := []rgb.NativeController{{Name: "test controller"}}
	got, err := discoverNativeSafely(func() ([]rgb.NativeController, error) {
		return want, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].Name != want[0].Name {
		t.Fatalf("unexpected devices: %#v", got)
	}
}
