package engine

import (
	"fmt"
	"runtime/debug"
	"time"

	"lcdlite/internal/rgb"
)

// ScanNativeRGB performs a single user-requested controller information probe.
// It is never called from Engine.Start and never sends LED/effect/persistence reports.
func (e *Engine) ScanNativeRGB() error {
	e.nativeScanMu.Lock()
	defer e.nativeScanMu.Unlock()
	return scanNativeRGBWith(e, rgb.DiscoverNative, rgb.ProbeNative)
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

	info, probeErr := probe(devices[0])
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

func setNativeRGBState(e *Engine, devices []rgb.NativeController, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.NativeRGBScanned = true
	e.st.NativeRGBDevices = devices
	e.st.NativeRGBInfo = nil
	e.st.NativeRGBLastError = ""
	if err != nil {
		e.st.NativeRGBLastError = err.Error()
	} else if len(devices) == 0 {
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

// rgbLoop performs read-only native hardware discovery. It never sends a
// feature report or changes lighting; output remains disabled until the
// controller protocol has been verified. Failures are isolated from LCD
// playback and logged only when the error changes.
func (e *Engine) rgbLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	lastError := ""
	for {
		devices, err := discoverNativeSafely(rgb.DiscoverNative)
		setNativeRGBState(e, devices, err)
		if err != nil {
			if err.Error() != lastError {
				Logf("native RGB discovery: %v", err)
			}
			lastError = err.Error()
		} else {
			lastError = ""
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

		if !wasEnabled {
			e.mu.Lock()
			e.st.RGBSampling = true
			e.st.RGBLastError = ""
			e.mu.Unlock()
			wasEnabled = true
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
