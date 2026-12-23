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

func TestScanNativeRGBWithUpdatesStateAndReadsInfo(t *testing.T) {
	e := &Engine{}
	want := []rgb.NativeController{{Name: "test controller", Vendor: "GIGABYTE", VID: 0x048D, PID: 0x5711}}
	probed := false
	err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return want, nil
	}, func(got rgb.NativeController) (rgb.NativeHardwareInfo, error) {
		probed = true
		if got.PID != 0x5711 {
			t.Fatalf("probe received unexpected controller: %+v", got)
		}
		return rgb.NativeHardwareInfo{BoardName: "test board"}, nil
	})
	if err != nil {
		t.Fatalf("scan returned error: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !probed {
		t.Fatal("controller info probe was not called")
	}
	if !e.st.NativeRGBScanned || len(e.st.NativeRGBDevices) != 1 || e.st.NativeRGBDevices[0].Name != want[0].Name {
		t.Fatalf("scan state not updated: %+v", e.st)
	}
	if e.st.NativeRGBInfo == nil || e.st.NativeRGBInfo.BoardName != "test board" {
		t.Fatalf("probe information was not saved: %+v", e.st.NativeRGBInfo)
	}
	if e.st.NativeRGBLastError != "" {
		t.Fatalf("unexpected scan message: %q", e.st.NativeRGBLastError)
	}
}

func TestScanNativeRGBWithReportsNoControllerAndSkipsProbe(t *testing.T) {
	e := &Engine{}
	probed := false
	if err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return nil, nil
	}, func(rgb.NativeController) (rgb.NativeHardwareInfo, error) {
		probed = true
		return rgb.NativeHardwareInfo{}, nil
	}); err != nil {
		t.Fatalf("empty scan returned error: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if probed {
		t.Fatal("probe must not run when no controller is found")
	}
	if !e.st.NativeRGBScanned || e.st.NativeRGBLastError == "" || len(e.st.NativeRGBDevices) != 0 {
		t.Fatalf("empty scan state not reported: %+v", e.st)
	}
}

func TestScanNativeRGBWithRecordsDiscoveryErrorAndSkipsProbe(t *testing.T) {
	e := &Engine{}
	wantErr := errors.New("simulated HID error")
	probed := false
	err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return nil, wantErr
	}, func(rgb.NativeController) (rgb.NativeHardwareInfo, error) {
		probed = true
		return rgb.NativeHardwareInfo{}, nil
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("scan error = %v, want %v", err, wantErr)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if probed {
		t.Fatal("probe must not run after discovery error")
	}
	if !e.st.NativeRGBScanned || e.st.NativeRGBLastError != wantErr.Error() {
		t.Fatalf("scan error state not reported: %+v", e.st)
	}
}

func TestScanNativeRGBWithRecordsProbeError(t *testing.T) {
	e := &Engine{}
	wantErr := errors.New("feature report unavailable")
	err := scanNativeRGBWith(e, func() ([]rgb.NativeController, error) {
		return []rgb.NativeController{{Name: "controller"}}, nil
	}, func(rgb.NativeController) (rgb.NativeHardwareInfo, error) {
		return rgb.NativeHardwareInfo{}, wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("probe error = %v, want %v", err, wantErr)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.st.NativeRGBDevices) != 1 || e.st.NativeRGBInfo != nil {
		t.Fatalf("controller discovery should be retained, info should remain unavailable: %+v", e.st)
	}
	if !strings.Contains(e.st.NativeRGBLastError, wantErr.Error()) {
		t.Fatalf("probe error not reflected in status: %q", e.st.NativeRGBLastError)
	}
}
