package engine

import (
	"fmt"
	"runtime/debug"
	"time"

	"lcdlite/internal/rgb"
)

// ScanNativeRGB performs a read-only controller information/calibration probe.
// It is used when the user enables sync and to resume a previously enabled
// session after restart or controller reconnection. It never sends LED/effect reports.
func (e *Engine) ScanNativeRGB() error {
	e.nativeScanMu.Lock()
	defer e.nativeScanMu.Unlock()

	e.mu.Lock()
	active := e.st.NativeRGBActive
	e.mu.Unlock()
	if active {
		return fmt.Errorf("turn off native sync before scanning the controller again")
	}
	if err := scanNativeRGBWith(e, rgb.DiscoverNative, rgb.ProbeNative); err != nil {
		return err
	}

	settings := e.Cfg.GetRGB()
	if !settings.NativeRestorePending {
		return nil
	}
	snapshot := e.nativeRGBSnapshot()
	if !snapshot.scanned || len(snapshot.devices) == 0 || snapshot.info == nil {
		return fmt.Errorf("a previous native RGB session needs recovery, but the controller information is unavailable")
	}
	return recoverNativeRGBWith(e, snapshot.devices[0], settings.NativeOriginalCountCodes, runNativeRGBRestoreSafely)
}

// scanNativeRGBWith is split out so tests can inject a scanner without hardware.
func scanNativeRGBWith(e *Engine, discover func() ([]rgb.NativeController, error), probe func(rgb.NativeController) (rgb.NativeHardwareInfo, error)) error {
	devices, err := discoverNativeSafely(discover)
	setNativeRGBState(e, devices, err)
	if err != nil {
		Logf("user-requested native RGB scan: %v", err)
		return err
	}
	if len(devices) == 0 {
		return nil
	}

	info, probeErr := probeNativeSafely(probe, devices[0])
	e.mu.Lock()
	if probeErr != nil {
		e.st.NativeRGBLastError = "Controller detected, but its information report could not be read: " + probeErr.Error()
		e.st.NativeRGBInfo = nil
	} else {
		e.st.NativeRGBInfo = &info
		e.st.NativeRGBLastError = ""
	}
	e.mu.Unlock()
	if probeErr != nil {
		Logf("user-requested native RGB information query: %v", probeErr)
	}
	return probeErr
}

func probeNativeSafely(probe func(rgb.NativeController) (rgb.NativeHardwareInfo, error), controller rgb.NativeController) (info rgb.NativeHardwareInfo, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			info = rgb.NativeHardwareInfo{}
			err = fmt.Errorf("native RGB information probe panic: %v\\n%s", recovered, debug.Stack())
		}
	}()
	return probe(controller)
}

// recoverNativeRGBWith is shared with tests so interrupted-session recovery
// can be validated without opening a physical HID device.
func recoverNativeRGBWith(
	e *Engine,
	controller rgb.NativeController,
	originalCodes [6]uint8,
	restore func(rgb.NativeController, [6]uint8) error,
) error {
	if err := restore(controller, originalCodes); err != nil {
		e.mu.Lock()
		e.st.NativeRGBLastError = "Previous native RGB session recovery failed: " + err.Error()
		e.mu.Unlock()
		return err
	}
	if err := e.clearNativeRGBRestorePending(); err != nil {
		e.mu.Lock()
		e.st.NativeRGBLastError = "Lighting was restored, but the recovery marker could not be cleared: " + err.Error()
		e.mu.Unlock()
		return err
	}
	e.mu.Lock()
	if e.st.NativeRGBInfo != nil {
		info := *e.st.NativeRGBInfo
		info.ARGBCountCodes = originalCodes
		e.st.NativeRGBInfo = &info
	}
	e.st.NativeRGBRecovered = true
	e.st.NativeRGBLastError = ""
	e.mu.Unlock()
	return nil
}

func setNativeRGBState(e *Engine, devices []rgb.NativeController, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.NativeRGBScanned = true
	e.st.NativeRGBRecovered = false
	e.st.NativeRGBDevices = devices
	e.st.NativeRGBInfo = nil
	e.st.NativeRGBLastError = ""
	if err != nil {
		e.st.NativeRGBLastError = err.Error()
	} else if len(devices) == 0 {
		e.st.NativeRGBLastError = "No supported Gigabyte IT5711 controller was found."
	}
}

// setNativeRGBDiscoveryState refreshes the periodic device list while keeping
// a successful read-only controller probe when the same HID device remains
// present. The probe contains the per-output color calibration required by
// the writer; dropping it on every discovery poll would interrupt sync.
func setNativeRGBDiscoveryState(e *Engine, devices []rgb.NativeController, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	same := len(devices) == len(e.st.NativeRGBDevices)
	if same {
		for i := range devices {
			a, b := devices[i], e.st.NativeRGBDevices[i]
			if a.VID != b.VID || a.PID != b.PID || a.UsagePage != b.UsagePage ||
				a.Usage != b.Usage || a.FeatureReportBytes != b.FeatureReportBytes {
				same = false
				break
			}
		}
	}
	e.st.NativeRGBScanned = true
	e.st.NativeRGBDevices = devices
	if err != nil {
		e.st.NativeRGBInfo = nil
		e.st.NativeRGBLastError = err.Error()
		return
	}
	if !same {
		e.st.NativeRGBInfo = nil
		e.st.NativeRGBRecovered = false
		e.st.NativeRGBLastError = ""
	}
	if len(devices) == 0 {
		e.st.NativeRGBInfo = nil
		e.st.NativeRGBLastError = "No supported Gigabyte IT5711 controller was found."
	}
}

// discoverNativeSafely isolates optional HID discovery from the LCD engine.
// Windows HID enumeration uses low-level system APIs; a panic there must not
// terminate the entire process (Go exits with code 2 for an unrecovered panic).
func discoverNativeSafely(discover func() ([]rgb.NativeController, error)) (devices []rgb.NativeController, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			devices = nil
			err = fmt.Errorf("native RGB discovery panic: %v\n%s", recovered, debug.Stack())
		}
	}()
	return discover()
}

// nativeRGBDiscoveryRequired keeps startup passive when lighting sync is off,
// but continues discovery when sync is enabled or a previous session still
// needs its saved controller settings restored.
func nativeRGBDiscoveryRequired(nativeEnabled, restorePending bool) bool {
	return nativeEnabled || restorePending
}

// rgbLoop performs periodic read-only HID discovery. When native sync is
// enabled, it also requests controller information/calibration reports as
// needed. It never sends LED/effect reports; output remains in its own worker.
func (e *Engine) rgbLoop() {
	e.rgbLoopWith(rgb.DiscoverNative, e.ScanNativeRGB)
}

// rgbLoopWith keeps the discovery worker deterministic in tests by accepting
// read-only discovery and probe functions.
func (e *Engine) rgbLoopWith(
	discover func() ([]rgb.NativeController, error),
	scan func() error,
) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	lastError := ""
	var lastProbeAt time.Time
	for {
		settings := e.Cfg.GetRGB()
		if !nativeRGBDiscoveryRequired(settings.NativeEnabled, settings.NativeRestorePending) {
			select {
			case <-e.ctx.Done():
				return
			case <-ticker.C:
				continue
			}
		}

		// Discovery shares the controller lock with probes, writes and restores.
		e.nativeScanMu.Lock()
		devices, err := discoverNativeSafely(discover)
		setNativeRGBDiscoveryState(e, devices, err)
		e.nativeScanMu.Unlock()
		if err != nil {
			if err.Error() != lastError {
				Logf("native RGB discovery: %v", err)
			}
			lastError = err.Error()
		} else {
			lastError = ""
			// If sync was enabled before the app closed, restore its read-only
			// controller probe automatically after restart or reconnection.
			if nativeRGBDiscoveryRequired(settings.NativeEnabled, settings.NativeRestorePending) && len(devices) > 0 {
				e.mu.Lock()
				needsProbe := e.st.NativeRGBInfo == nil && !e.st.NativeRGBActive
				e.mu.Unlock()
				if needsProbe && (lastProbeAt.IsZero() || time.Since(lastProbeAt) >= 4*time.Second) {
					lastProbeAt = time.Now()
					if probeErr := scan(); probeErr != nil && probeErr.Error() != lastError {
						Logf("native RGB automatic controller probe: %v", probeErr)
						lastError = probeErr.Error()
					}
				}
			}
		}
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}


// rgbColorLoop samples the latest immutable preview frame at a low rate.
// It performs no device discovery or hardware writes and never blocks LCD
// playback. The worker is enabled only when the user turns on color analysis.
func (e *Engine) rgbColorLoop() {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	var wasEnabled bool
	var initialized bool
	var lastVersion int64
	var lastSampleAt time.Time
	var current [3]uint8

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
		}

		settings := e.Cfg.GetRGB()
		if !settings.Enabled && !settings.NativeEnabled {
			if wasEnabled {
				e.mu.Lock()
				e.st.RGBSampling = false
				e.st.RGBPalette = false
				e.st.RGBColor = ""
				e.st.RGBLastError = ""
				e.mu.Unlock()
			}
			wasEnabled = false
			initialized = false
			lastVersion = 0
			lastSampleAt = time.Time{}
			continue
		}

		// GIFs use one cached palette computed while the sequence is built.
		// Do not decode JPEG previews or follow animation frames for RGB output.
		if palette, ok := e.currentGIFPalette(); ok {
			e.mu.Lock()
			e.st.RGBColor = rgb.ColorHex(palette)
			e.st.RGBSampling = false
			e.st.RGBPalette = true
			e.st.RGBLastError = ""
			e.mu.Unlock()
			wasEnabled = true
			initialized = false
			lastVersion = 0
			lastSampleAt = time.Time{}
			continue
		}

		if !wasEnabled {
			e.mu.Lock()
			e.st.RGBSampling = true
			e.st.RGBPalette = false
			e.st.RGBLastError = ""
			e.mu.Unlock()
			wasEnabled = true
		} else {
			e.mu.Lock()
			e.st.RGBPalette = false
			e.mu.Unlock()
		}

		jpegFrame, version := e.PreviewFrame()
		if len(jpegFrame) == 0 || version == 0 || version == lastVersion {
			continue
		}

		interval := time.Duration(settings.UpdateMs) * time.Millisecond
		if interval < 500*time.Millisecond {
			interval = 500 * time.Millisecond
		}
		if !lastSampleAt.IsZero() && time.Since(lastSampleAt) < interval {
			continue
		}

		r, g, b, err := rgb.SampleJPEG(jpegFrame)
		lastVersion = version
		lastSampleAt = time.Now()
		if err != nil {
			e.mu.Lock()
			e.st.RGBLastError = err.Error()
			e.mu.Unlock()
			continue
		}

		next := [3]uint8{r, g, b}
		if initialized {
			current = rgb.BlendColor(current, next, 0.35)
		} else {
			current = next
			initialized = true
		}

		e.mu.Lock()
		e.st.RGBColor = rgb.ColorHex(current)
		e.st.RGBLastError = ""
		e.mu.Unlock()
	}
}
