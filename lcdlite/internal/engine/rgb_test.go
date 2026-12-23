package engine

import (
	"errors"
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


func TestScanNativeRGBWithUpdatesStateWithoutHardwareWrites(t *testing.T) {
	e := &Engine{}
	want := []rgb.NativeController{{Name: "test controller", Vendor: "GIGABYTE", VID: 0x048D, PID: 0x5711}}
	err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return want, nil
	})
	if err != nil {
		t.Fatalf("scan returned error: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.st.NativeRGBScanned || len(e.st.NativeRGBDevices) != 1 || e.st.NativeRGBDevices[0].Name != want[0].Name {
		t.Fatalf("scan state not updated: %+v", e.st)
	}
	if e.st.NativeRGBLastError != "" {
		t.Fatalf("unexpected scan message: %q", e.st.NativeRGBLastError)
	}
}

func TestScanNativeRGBWithReportsNoController(t *testing.T) {
	e := &Engine{}
	if err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return nil, nil
	}); err != nil {
		t.Fatalf("empty scan returned error: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.st.NativeRGBScanned || e.st.NativeRGBLastError == "" || len(e.st.NativeRGBDevices) != 0 {
		t.Fatalf("empty scan state not reported: %+v", e.st)
	}
}

func TestScanNativeRGBWithRecordsScannerError(t *testing.T) {
	e := &Engine{}
	wantErr := errors.New("simulated HID error")
	err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return nil, wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("scan error = %v, want %v", err, wantErr)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.st.NativeRGBScanned || e.st.NativeRGBLastError != wantErr.Error() {
		t.Fatalf("scan error state not reported: %+v", e.st)
	}
}
