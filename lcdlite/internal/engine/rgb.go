package engine

import (
	"time"

	"lcdlite/internal/rgb"
)

func (e *Engine) setNativeRGBState(devices []rgb.NativeController, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.NativeRGBScanned = true
	e.st.NativeRGBDevices = devices
	e.st.NativeRGBLastError = ""
	if err != nil {
		e.st.NativeRGBLastError = err.Error()
	}
}

// rgbLoop performs read-only native hardware discovery. It never sends a
// feature report or changes lighting; output remains disabled until the
// controller protocol has been verified on the target hardware.
func (e *Engine) rgbLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		devices, err := rgb.DiscoverNative()
		e.setNativeRGBState(devices, err)
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
