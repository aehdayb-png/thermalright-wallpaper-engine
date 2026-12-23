package engine

import (
	"fmt"
	"runtime/debug"
	"time"

	"lcdlite/internal/rgb"
)

func setNativeRGBState(e *Engine, devices []rgb.NativeController, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.NativeRGBScanned = true
	e.st.NativeRGBDevices = devices
	e.st.NativeRGBLastError = ""
	if err != nil {
		e.st.NativeRGBLastError = err.Error()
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
