package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"lcdlite/internal/config"
	"lcdlite/internal/rgb"
)

const supportedNativeBoard = "GIGABYTE B850 AORUS ELITE WIFI7 ICE"

type nativeRGBSnapshot struct {
	scanned bool
	devices []rgb.NativeController
	info    *rgb.NativeHardwareInfo
	color   string
}

func nativeFramesFromConfig(_ config.RGBSync, info rgb.NativeHardwareInfo, color [3]uint8) ([]rgb.NativeARGBFrame, error) {
	if info.ChipID != rgb.GigabyteIT5711ChipID || info.BoardName != supportedNativeBoard {
		return nil, fmt.Errorf(
			"native output requires the verified %s IT5711 controller (chip 0x%08X; detected board %q)",
			supportedNativeBoard, info.ChipID, info.BoardName,
		)
	}

	// No connector selection is needed. Use every 5V ARGB output for which
	// the controller supplies valid channel-order calibration. Ports with no
	// calibration (commonly unused ports) are skipped automatically.
	// 256 is the controller's maximum supported range, not a physical LED
	// count supplied or guessed by the user.
	type mapping struct {
		header    byte
		orderSlot int
		name      string
	}
	mappings := []mapping{
		{header: rgb.IT5711ARGBHeader1, orderSlot: 0, name: "D_LED1"},
		{header: rgb.IT5711ARGBHeader2, orderSlot: 1, name: "D_LED2"},
		{header: rgb.IT5711ARGBHeader3, orderSlot: 2, name: "D_LED3"},
	}

	frames := make([]rgb.NativeARGBFrame, 0, len(mappings))
	for _, m := range mappings {
		order := strings.ToUpper(strings.TrimSpace(info.ARGBColorOrders[m.orderSlot]))
		if len(order) != 3 || strings.Count(order, "R") != 1 ||
			strings.Count(order, "G") != 1 || strings.Count(order, "B") != 1 {
			continue
		}
		frames = append(frames, rgb.NativeARGBFrame{
			Header: m.header, LEDCount: rgb.IT5711ARGBMaxLEDs,
			Color: color, ColorOrder: order,
		})
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("the controller did not provide valid color calibration for any 5V ARGB output")
	}
	return frames, nil
}

func parseRGBHex(value string) ([3]uint8, error) {
	var out [3]uint8
	value = strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(value) != 6 {
		return out, fmt.Errorf("waiting for a valid wallpaper color")
	}
	v, err := strconv.ParseUint(value, 16, 24)
	if err != nil {
		return out, fmt.Errorf("invalid sampled wallpaper color")
	}
	out[0] = uint8(v >> 16)
	out[1] = uint8(v >> 8)
	out[2] = uint8(v)
	return out, nil
}

func (e *Engine) nativeRGBSnapshot() nativeRGBSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := nativeRGBSnapshot{
		scanned: e.st.NativeRGBScanned,
		devices: append([]rgb.NativeController(nil), e.st.NativeRGBDevices...),
		color:   e.st.RGBColor,
	}
	if e.st.NativeRGBInfo != nil {
		info := *e.st.NativeRGBInfo
		out.info = &info
	}
	return out
}

func (e *Engine) persistNativeRGBRestoreBaseline(codes [6]uint8) error {
	return e.Cfg.Update(func(c *config.Config) {
		c.RGB.NativeOriginalCountCodes = codes
		c.RGB.NativeRestorePending = true
	})
}

func (e *Engine) clearNativeRGBRestorePending() error {
	return e.Cfg.Update(func(c *config.Config) {
		c.RGB.NativeRestorePending = false
	})
}

func (e *Engine) setNativeRGBOutput(active bool, err error, updated time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.NativeRGBActive = active
	if err != nil {
		e.st.NativeRGBOutputError = err.Error()
	} else {
		e.st.NativeRGBOutputError = ""
	}
	if !updated.IsZero() {
		e.st.NativeRGBLastUpdate = updated.Format(time.RFC3339)
	}
}

func nativeFramesSignature(frames []rgb.NativeARGBFrame) string {
	var b strings.Builder
	for _, frame := range frames {
		fmt.Fprintf(&b, "%02X:%d:%s;", frame.Header, frame.LEDCount, frame.ColorOrder)
	}
	return b.String()
}

func runNativeRGBWriteSafely(controller rgb.NativeController, frames []rgb.NativeARGBFrame, current [6]uint8, configure bool, beforeWrite func() error) (codes [6]uint8, mayHaveChanged bool, err error) {
	return runNativeRGBWriteSafelyWith(rgb.WriteNativeARGBColor, controller, frames, current, configure, beforeWrite)
}

func runNativeRGBWriteSafelyWith(
	write func(rgb.NativeController, []rgb.NativeARGBFrame, [6]uint8, bool, func() error) ([6]uint8, bool, error),
	controller rgb.NativeController,
	frames []rgb.NativeARGBFrame,
	current [6]uint8,
	configure bool,
	beforeWrite func() error,
) (codes [6]uint8, mayHaveChanged bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			codes = current
			mayHaveChanged = true // a panic can occur after a partial HID write
			err = fmt.Errorf("native RGB output panic: %v", recovered)
		}
	}()
	return write(controller, frames, current, configure, beforeWrite)
}

func runNativeRGBRestoreSafely(controller rgb.NativeController, original [6]uint8) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("native RGB restore panic: %v", recovered)
		}
	}()
	return rgb.RestoreNativeARGB(controller, original)
}

// nativeOutputReady prevents any further LED writes while a previous
// hardware restore is outstanding.
func nativeOutputReady(restoreRequired bool, restore func() bool) bool {
	if !restoreRequired {
		return true
	}
	return restore != nil && restore()
}

func (e *Engine) rgbHardwareLoop() {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	var active bool
	var controller rgb.NativeController
	var originalCodes, currentCodes [6]uint8
	var lastColor, lastSignature, lastError string
	var lastWrite time.Time
	var lastRestoreAttempt time.Time
	var restoreRequired bool

	restore := func(force bool) bool {
		if !active {
			return true
		}
		if !force && !lastRestoreAttempt.IsZero() && time.Since(lastRestoreAttempt) < time.Second {
			return false
		}
		lastRestoreAttempt = time.Now()
		e.nativeScanMu.Lock()
		err := runNativeRGBRestoreSafely(controller, originalCodes)
		e.nativeScanMu.Unlock()
		if err != nil {
			restoreRequired = true
			// Invalidate the prior color signature. No color-only packet may be
			// sent until the built-in mode/count baseline has been restored.
			lastColor, lastSignature = "", ""
			if err.Error() != lastError {
				Logf("native RGB restore: %v", err)
			}
			lastError = err.Error()
			e.setNativeRGBOutput(true, err, time.Time{})
			return false
		}
		if err := e.clearNativeRGBRestorePending(); err != nil {
			Logf("native RGB restore completed but recovery marker could not be cleared: %v", err)
		}
		active = false
		restoreRequired = false
		lastColor, lastSignature = "", ""
		lastWrite = time.Time{}
		lastError = ""
		e.setNativeRGBOutput(false, nil, time.Time{})
		return true
	}

	defer func() {
		if !restore(true) {
			e.setNativeRGBOutput(false, fmt.Errorf("native RGB output could not be restored during shutdown"), time.Time{})
		}
	}()

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
		}

		if !nativeOutputReady(restoreRequired, func() bool { return restore(false) }) {
			continue
		}

		settings := e.Cfg.GetRGB()
		if e.Simulate {
			if active && !restore(false) { continue }
			if settings.NativeEnabled {
				e.setNativeRGBOutput(false, fmt.Errorf("native hardware output is disabled in simulation mode"), time.Time{})
			} else {
				e.setNativeRGBOutput(false, nil, time.Time{})
			}
			continue
		}
		if !settings.NativeEnabled {
			if active {
				restore(false)
			} else {
				e.setNativeRGBOutput(false, nil, time.Time{})
			}
			continue
		}

		snapshot := e.nativeRGBSnapshot()
		if !snapshot.scanned || len(snapshot.devices) == 0 {
			err := fmt.Errorf("scan the motherboard controller before enabling native sync")
			if active && !restore(false) { continue }
			e.setNativeRGBOutput(false, err, time.Time{})
			continue
		}
		if snapshot.info == nil {
			err := fmt.Errorf("controller information and calibration are not available; scan again")
			if active && !restore(false) { continue }
			e.setNativeRGBOutput(false, err, time.Time{})
			continue
		}

		color, err := parseRGBHex(snapshot.color)
		if err != nil {
			if active && !restore(false) { continue }
			e.setNativeRGBOutput(false, err, time.Time{})
			continue
		}
		frames, err := nativeFramesFromConfig(settings, *snapshot.info, color)
		if err != nil {
			if active {
				if !restore(false) {
					continue
				}
			}
			e.setNativeRGBOutput(false, err, time.Time{})
			continue
		}

		signature := nativeFramesSignature(frames)
		if active && signature != lastSignature {
			// Return to the known built-in state before changing which header
			// masks/counts are owned by this app.
			if !restore(false) {
				continue
			}
		}

		interval := time.Duration(settings.UpdateMs) * time.Millisecond
		if _, hasGIFPalette := e.currentGIFPalette(); hasGIFPalette {
			// A GIF palette is computed once at source-build time. Apply it on
			// the next hardware tick instead of waiting for the legacy sampler
			// interval; no frame-by-frame update stream is needed.
			interval = 250 * time.Millisecond
		} else if interval < 500*time.Millisecond {
			interval = 500 * time.Millisecond
		}
		if active && colorHex(color) == lastColor && signature == lastSignature {
			continue
		}
		if !lastWrite.IsZero() && time.Since(lastWrite) < interval {
			continue
		}

		configure := !active
		var beforeWrite func() error
		if configure {
			controller = snapshot.devices[0]
			originalCodes = snapshot.info.ARGBCountCodes
			currentCodes = originalCodes
			beforeWrite = func() error {
				return e.persistNativeRGBRestoreBaseline(originalCodes)
			}
		}

		e.nativeScanMu.Lock()
		updatedCodes, mayHaveChanged, writeErr := runNativeRGBWriteSafely(controller, frames, currentCodes, configure, beforeWrite)
		if writeErr == nil {
			active = true
			currentCodes = updatedCodes
			lastColor = colorHex(color)
			lastSignature = signature
			lastWrite = time.Now()
			lastError = ""
			// Publish active state before releasing the HID lock so a manual
			// rescan cannot mistake an in-flight completed write for an idle device.
			e.setNativeRGBOutput(true, nil, lastWrite)
		} else if mayHaveChanged && !active {
			// A failed call can still have changed LED counts or mode. Mark it
			// active under the HID lock so a queued rescan cannot overwrite it.
			active = true
			e.setNativeRGBOutput(true, writeErr, time.Time{})
		}
		e.nativeScanMu.Unlock()

		if writeErr != nil {
			if active && !restore(false) {
				continue
			}
			if writeErr.Error() != lastError {
				Logf("native RGB output: %v", writeErr)
			}
			lastError = writeErr.Error()
			lastWrite = time.Now() // throttle repeated HID failures to the configured sync interval
			e.setNativeRGBOutput(false, writeErr, time.Time{})
			continue
		}
	}
}

func colorHex(color [3]uint8) string {
	return fmt.Sprintf("#%02x%02x%02x", color[0], color[1], color[2])
}

