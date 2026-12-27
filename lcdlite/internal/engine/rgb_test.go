package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"lcdlite/internal/config"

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


func TestNativeFramesFromConfigAutomaticallyUsesAllARGBOutputs(t *testing.T) {
	info := rgb.NativeHardwareInfo{
		BoardName: supportedNativeBoard,
		ChipID: rgb.GigabyteIT5711ChipID,
		ARGBColorOrders: [4]string{"RGB", "BGR", "GRB", "RGB"},
		CalibrationAvailable: true,
	}
	color := [3]uint8{0x12, 0x34, 0x56}
	// Old per-header settings are deliberately ignored. Users should not
	// need to identify a connector or count physical LEDs.
	settings := config.RGBSync{}
	frames, err := nativeFramesFromConfig(settings, info, color)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 {
		t.Fatalf("frame count=%d, want all 3 supported ARGB outputs", len(frames))
	}
	wantHeaders := []byte{rgb.IT5711ARGBHeader1, rgb.IT5711ARGBHeader2, rgb.IT5711ARGBHeader3}
	wantOrders := []string{"RGB", "BGR", "GRB"}
	for i, frame := range frames {
		if frame.Header != wantHeaders[i] {
			t.Fatalf("frame %d header=0x%02X, want 0x%02X", i, frame.Header, wantHeaders[i])
		}
		if frame.LEDCount != rgb.IT5711ARGBMaxLEDs {
			t.Fatalf("frame %d range=%d, want controller maximum %d", i, frame.LEDCount, rgb.IT5711ARGBMaxLEDs)
		}
		if frame.ColorOrder != wantOrders[i] {
			t.Fatalf("frame %d order=%q, want %q", i, frame.ColorOrder, wantOrders[i])
		}
		if frame.Color != color {
			t.Fatalf("frame %d color=%v, want %v", i, frame.Color, color)
		}
	}
}

func TestNativeFramesFromConfigRejectsUnsupportedBoard(t *testing.T) {
	info := rgb.NativeHardwareInfo{BoardName: "Unknown board", ChipID: rgb.GigabyteIT5711ChipID}
	if _, err := nativeFramesFromConfig(config.RGBSync{}, info, [3]uint8{1, 2, 3}); err == nil {
		t.Fatal("expected unsupported board to be rejected")
	}
}

func TestNativeFramesFromConfigSkipsPortsWithoutCalibration(t *testing.T) {
	info := rgb.NativeHardwareInfo{
		BoardName: supportedNativeBoard, ChipID: rgb.GigabyteIT5711ChipID,
		ARGBColorOrders: [4]string{"RGB", "BGR", "UNKNOWN", "RGB"},
		CalibrationAvailable: false,
	}
	frames, err := nativeFramesFromConfig(config.RGBSync{}, info, [3]uint8{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0].Header != rgb.IT5711ARGBHeader1 || frames[1].Header != rgb.IT5711ARGBHeader2 {
		t.Fatalf("uncalibrated port was not skipped automatically: %+v", frames)
	}
}


func TestNativeFramesFromConfigRejectsWhenNoOutputHasCalibration(t *testing.T) {
	info := rgb.NativeHardwareInfo{
		BoardName: supportedNativeBoard, ChipID: rgb.GigabyteIT5711ChipID,
		ARGBColorOrders: [4]string{"UNKNOWN", "OFF", "XYZ", "RGB"},
		CalibrationAvailable: true,
	}
	if _, err := nativeFramesFromConfig(config.RGBSync{}, info, [3]uint8{1, 2, 3}); err == nil {
		t.Fatal("expected no-valid-calibration error")
	}
}

func TestParseRGBHex(t *testing.T) {
	got, err := parseRGBHex("#12aBef")
	if err != nil {
		t.Fatal(err)
	}
	if got != [3]uint8{0x12, 0xAB, 0xEF} {
		t.Fatalf("parsed color=%v", got)
	}
	if _, err := parseRGBHex("bad"); err == nil {
		t.Fatal("expected invalid color error")
	}
}


func TestNativeRGBSnapshotKeepsOriginalControllerCountBaselineImmutable(t *testing.T) {
	original := [6]uint8{4, 3, 2, 1, 0, 4}
	e := &Engine{st: Status{NativeRGBInfo: &rgb.NativeHardwareInfo{ARGBCountCodes: original}}}
	snapshot := e.nativeRGBSnapshot()
	if snapshot.info == nil {
		t.Fatal("controller information is missing")
	}
	snapshot.info.ARGBCountCodes = [6]uint8{0, 0, 0, 0, 0, 0}
	e.mu.Lock()
	got := e.st.NativeRGBInfo.ARGBCountCodes
	e.mu.Unlock()
	if got != original {
		t.Fatalf("snapshot mutation changed restore baseline: got %v want %v", got, original)
	}
}

func TestRunNativeRGBWriteSafelyPropagatesPartialChangeFlag(t *testing.T) {
	controller := rgb.NativeController{VID: rgb.GigabyteRGBVendorID, PID: rgb.GigabyteRGBProductID}
	wantCodes := [6]uint8{1, 2, 3, 4, 0, 1}
	sentinel := errors.New("color packet failed after mode switch")
	codes, changed, err := runNativeRGBWriteSafelyWith(
		func(rgb.NativeController, []rgb.NativeARGBFrame, [6]uint8, bool, func() error) ([6]uint8, bool, error) {
			return wantCodes, true, sentinel
		},
		controller, nil, [6]uint8{}, false, nil,
	)
	if !errors.Is(err, sentinel) || !changed || codes != wantCodes {
		t.Fatalf("result codes=%v changed=%v err=%v", codes, changed, err)
	}
}

func TestRunNativeRGBWriteSafelyMarksPanicsAsPotentialPartialWrites(t *testing.T) {
	current := [6]uint8{1, 2, 3, 4, 0, 1}
	codes, changed, err := runNativeRGBWriteSafelyWith(
		func(rgb.NativeController, []rgb.NativeARGBFrame, [6]uint8, bool, func() error) ([6]uint8, bool, error) {
			panic("simulated panic during feature-report send")
		},
		rgb.NativeController{}, nil, current, false, nil,
	)
	if err == nil || !strings.Contains(err.Error(), "simulated panic") {
		t.Fatalf("unexpected panic conversion: %v", err)
	}
	if !changed || codes != current {
		t.Fatalf("panic result codes=%v changed=%v, want current=%v true", codes, changed, current)
	}
}

func TestRunNativeRGBWriteSafelyDoesNotMarkPreflightFailuresAsPartial(t *testing.T) {
	sentinel := errors.New("invalid channel calibration")
	codes, changed, err := runNativeRGBWriteSafelyWith(
		func(rgb.NativeController, []rgb.NativeARGBFrame, [6]uint8, bool, func() error) ([6]uint8, bool, error) {
			return [6]uint8{9, 9, 9, 9, 9, 9}, false, sentinel
		},
		rgb.NativeController{}, nil, [6]uint8{1, 2, 3, 4, 0, 1}, false, nil,
	)
	if !errors.Is(err, sentinel) || changed || codes != [6]uint8{9, 9, 9, 9, 9, 9} {
		t.Fatalf("preflight result codes=%v changed=%v err=%v", codes, changed, err)
	}
}


func TestPersistAndClearNativeRGBRestoreBaseline(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{Cfg: store}
	want := [6]uint8{4, 3, 2, 1, 0, 4}
	if err := e.persistNativeRGBRestoreBaseline(want); err != nil {
		t.Fatal(err)
	}
	got := store.GetRGB()
	if !got.NativeRestorePending || got.NativeOriginalCountCodes != want {
		t.Fatalf("persisted recovery state = pending:%v codes:%v", got.NativeRestorePending, got.NativeOriginalCountCodes)
	}
	if err := e.clearNativeRGBRestorePending(); err != nil {
		t.Fatal(err)
	}
	if store.GetRGB().NativeRestorePending {
		t.Fatal("recovery marker was not cleared")
	}
}

func TestRunNativeRGBWritePersistsBaselineBeforeCallingWriter(t *testing.T) {
	called := false
	beforeWrite := func() error {
		called = true
		return nil
	}
	_, changed, err := runNativeRGBWriteSafelyWith(
		func(_ rgb.NativeController, _ []rgb.NativeARGBFrame, current [6]uint8, _ bool, persist func() error) ([6]uint8, bool, error) {
			if persist == nil {
				t.Fatal("writer did not receive persistence callback")
			}
			if err := persist(); err != nil {
				return current, false, err
			}
			return current, true, nil
		},
		rgb.NativeController{}, nil, [6]uint8{}, true, beforeWrite,
	)
	if err != nil || !changed || !called {
		t.Fatalf("write result changed=%v called=%v err=%v", changed, called, err)
	}
}

func TestRunNativeRGBWriteStopsBeforeHardwareWhenBaselineCannotPersist(t *testing.T) {
	sentinel := errors.New("disk persistence failed")
	called := false
	_, changed, err := runNativeRGBWriteSafelyWith(
		func(_ rgb.NativeController, _ []rgb.NativeARGBFrame, current [6]uint8, _ bool, persist func() error) ([6]uint8, bool, error) {
			if persist != nil {
				if err := persist(); err != nil {
					return current, false, err
				}
			}
			called = true
			return current, true, nil
		},
		rgb.NativeController{}, nil, [6]uint8{}, true, func() error { return sentinel },
	)
	if !errors.Is(err, sentinel) || changed || called {
		t.Fatalf("baseline failure result changed=%v writerCalled=%v err=%v", changed, called, err)
	}
}


func TestRecoverNativeRGBWithRestoresSavedCodesAndClearsMarker(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := [6]uint8{4, 3, 2, 1, 0, 4}
	if err := store.Update(func(c *config.Config) {
		c.RGB.NativeRestorePending = true
		c.RGB.NativeOriginalCountCodes = original
	}); err != nil {
		t.Fatal(err)
	}
	e := &Engine{Cfg: store, st: Status{
		NativeRGBInfo: &rgb.NativeHardwareInfo{ARGBCountCodes: [6]uint8{0, 1, 2, 3, 4, 0}},
	}}
	called := false
	err = recoverNativeRGBWith(e, rgb.NativeController{PID: rgb.GigabyteRGBProductID}, original,
		func(controller rgb.NativeController, codes [6]uint8) error {
			called = true
			if controller.PID != rgb.GigabyteRGBProductID || codes != original {
				t.Fatalf("restore called with controller=%+v codes=%v", controller, codes)
			}
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("restore callback was not called")
	}
	if store.GetRGB().NativeRestorePending {
		t.Fatal("recovery marker was not cleared")
	}
	e.mu.Lock()
	recovered := e.st.NativeRGBRecovered
	gotCodes := e.st.NativeRGBInfo.ARGBCountCodes
	e.mu.Unlock()
	if !recovered || gotCodes != original {
		t.Fatalf("recovery state recovered=%v codes=%v", recovered, gotCodes)
	}
}

func TestRecoverNativeRGBWithKeepsMarkerWhenRestoreFails(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := [6]uint8{4, 3, 2, 1, 0, 4}
	if err := store.Update(func(c *config.Config) {
		c.RGB.NativeRestorePending = true
		c.RGB.NativeOriginalCountCodes = original
	}); err != nil {
		t.Fatal(err)
	}
	e := &Engine{Cfg: store}
	sentinel := errors.New("restore packet failed")
	err = recoverNativeRGBWith(e, rgb.NativeController{}, original,
		func(rgb.NativeController, [6]uint8) error { return sentinel },
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("recovery error=%v, want %v", err, sentinel)
	}
	if !store.GetRGB().NativeRestorePending {
		t.Fatal("failed recovery cleared the durable marker")
	}
	e.mu.Lock()
	message := e.st.NativeRGBLastError
	recovered := e.st.NativeRGBRecovered
	e.mu.Unlock()
	if message == "" || recovered {
		t.Fatalf("failed recovery status message=%q recovered=%v", message, recovered)
	}
}

func TestScanNativeRGBRefusesToRescanWhileOutputIsActive(t *testing.T) {
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{Cfg: store, st: Status{NativeRGBActive: true}}
	if err := e.ScanNativeRGB(); err == nil || !strings.Contains(err.Error(), "turn off native sync") {
		t.Fatalf("active rescan error=%v", err)
	}
}

func TestProbeNativeSafelyRecoversPanic(t *testing.T) {
	_, err := probeNativeSafely(func(rgb.NativeController) (rgb.NativeHardwareInfo, error) {
		panic("simulated native probe panic")
	}, rgb.NativeController{})
	if err == nil || !strings.Contains(err.Error(), "simulated native probe panic") {
		t.Fatalf("probe panic was not recovered: %v", err)
	}
}


func TestNativeOutputReadyBlocksWritesUntilRestoreSucceeds(t *testing.T) {
	called := false
	if !nativeOutputReady(false, func() bool {
		called = true
		return false
	}) {
		t.Fatal("output should be ready when no restore is pending")
	}
	if called {
		t.Fatal("restore callback should not run when restore is not pending")
	}

	if nativeOutputReady(true, func() bool { return false }) {
		t.Fatal("output must remain blocked while restore fails")
	}
	if !nativeOutputReady(true, func() bool { return true }) {
		t.Fatal("output should resume after restore succeeds")
	}
	if nativeOutputReady(true, nil) {
		t.Fatal("output must remain blocked if restore callback is unavailable")
	}
}

// Periodic HID discovery must not erase the calibration learned by the
// explicit read-only probe while the same controller remains connected.
func TestNativeRGBDiscoveryRefreshPreservesControllerCalibration(t *testing.T) {
	controller := rgb.NativeController{
		Name: "Gigabyte RGB", VID: rgb.GigabyteRGBVendorID, PID: rgb.GigabyteRGBProductID,
		UsagePage: rgb.GigabyteRGBUsagePage, Usage: rgb.GigabyteRGBUsage,
		FeatureReportBytes: 64,
	}
	info := &rgb.NativeHardwareInfo{
		BoardName: supportedNativeBoard, FirmwareVersion: "1.2.3.4",
		ARGBColorOrders: [4]string{"RGB", "BGR", "GRB", "RGB"},
		CalibrationAvailable: true,
	}
	e := &Engine{st: Status{
		NativeRGBScanned: true,
		NativeRGBDevices: []rgb.NativeController{controller},
		NativeRGBInfo: info,
	}}
	setNativeRGBDiscoveryState(e, []rgb.NativeController{controller}, nil)
	e.mu.Lock()
	got := e.st.NativeRGBInfo
	e.mu.Unlock()
	if got == nil || got.ARGBColorOrders[2] != "GRB" || !got.CalibrationAvailable {
		t.Fatalf("periodic discovery erased calibration: %+v", got)
	}

	setNativeRGBDiscoveryState(e, nil, nil)
	e.mu.Lock()
	got = e.st.NativeRGBInfo
	e.mu.Unlock()
	if got != nil {
		t.Fatal("controller calibration should be cleared after the controller disappears")
	}
}


func TestNativeRGBDiscoveryRequired(t *testing.T) {
	tests := []struct {
		name           string
		nativeEnabled  bool
		restorePending bool
		want           bool
	}{
		{name: "disabled with no interrupted session", want: false},
		{name: "enabled session", nativeEnabled: true, want: true},
		{name: "interrupted session still needs restore", restorePending: true, want: true},
		{name: "enabled session with pending restore", nativeEnabled: true, restorePending: true, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := nativeRGBDiscoveryRequired(tc.nativeEnabled, tc.restorePending); got != tc.want {
				t.Fatalf("nativeRGBDiscoveryRequired(%v, %v) = %v, want %v",
					tc.nativeEnabled, tc.restorePending, got, tc.want)
			}
		})
	}
}


func TestNativeRGBDiscoveryLoopStartupStates(t *testing.T) {
	cases := []struct {
		name           string
		nativeEnabled  bool
		restorePending bool
		wantDiscovery  bool
	}{
		{name: "enabled sync resumes after restart", nativeEnabled: true, wantDiscovery: true},
		{name: "pending restore runs even with sync disabled", restorePending: true, wantDiscovery: true},
		{name: "disabled sync stays passive", wantDiscovery: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := config.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Update(func(c *config.Config) {
				c.RGB.NativeEnabled = tc.nativeEnabled
				c.RGB.NativeRestorePending = tc.restorePending
			}); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			e := &Engine{Cfg: store, ctx: ctx}
			discovered := make(chan struct{}, 1)
			probed := make(chan struct{}, 1)
			done := make(chan struct{})

			discover := func() ([]rgb.NativeController, error) {
				discovered <- struct{}{}
				return []rgb.NativeController{{Name: "test controller", VID: 0x048D, PID: 0x5711}}, nil
			}
			scan := func() error {
				e.mu.Lock()
				e.st.NativeRGBInfo = &rgb.NativeHardwareInfo{BoardName: supportedNativeBoard}
				e.mu.Unlock()
				probed <- struct{}{}
				return nil
			}

			go func() {
				defer close(done)
				e.rgbLoopWith(discover, scan)
			}()

			if tc.wantDiscovery {
				select {
				case <-discovered:
				case <-time.After(time.Second):
					t.Fatal("discovery did not run for an enabled or recovery-pending session")
				}
				select {
				case <-probed:
				case <-time.After(time.Second):
					t.Fatal("controller probe did not run after discovery")
				}
			} else {
				select {
				case <-discovered:
					t.Fatal("discovery ran while native sync was disabled and no restore was pending")
				case <-time.After(50 * time.Millisecond):
				}
			}

			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("discovery loop did not stop after cancellation")
			}
		})
	}
}
