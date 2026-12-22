package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"lcdlite/internal/rgb"
)

func (e *Engine) setRGBState(connected bool, message, color string, devices []rgb.Device) {
	e.mu.Lock()
	e.st.RGBConnected = connected
	e.st.RGBLastError = message
	e.st.RGBColor = color
	e.st.RGBDevices = append([]rgb.Device(nil), devices...)
	e.mu.Unlock()
}

// rgbLoop is dormant while RGB sync is disabled. When enabled, it samples
// only the latest published JPEG at a low rate; it never runs in the LCD
// producer or USB sender and never queues frames.
func (e *Engine) rgbLoop() {
	var client *rgb.Client
	var devices []rgb.Device
	var lastAttempt time.Time
	var lastVersion int64
	var lastSelection string
	var lastUpdate time.Time
	var cr, cg, cb float64
	defer func() {
		if client != nil { _ = client.Close() }
	}()

	closeClient := func() {
		if client != nil { _ = client.Close(); client = nil }
		devices = nil
		lastVersion, lastSelection = 0, ""
		e.setRGBState(false, "", "", nil)
	}

	for {
		cfg := e.Cfg.Get().RGB
		if !cfg.Enabled {
			closeClient()
			select {
			case <-e.ctx.Done(): return
			case <-e.rgbWake:
			}
			continue
		}

		if client == nil {
			if time.Since(lastAttempt) < 5*time.Second {
				select {
				case <-e.ctx.Done(): return
				case <-e.rgbWake:
				case <-time.After(500*time.Millisecond):
				}
				continue
			}
			lastAttempt = time.Now()
			c, err := rgb.Connect(cfg.Address)
			if err != nil {
				e.setRGBState(false, err.Error(), "", nil)
				select {
				case <-e.ctx.Done(): return
				case <-e.rgbWake:
				case <-time.After(5*time.Second):
				}
				continue
			}
			client = c
			devices = client.Devices()
			lastVersion, lastSelection = 0, ""
			e.setRGBState(true, "", "", devices)
		}

		selected := append([]string(nil), cfg.Selected...)
		sort.Strings(selected)
		selectionKey := strings.Join(selected, "\x00")
		if selectionKey == "" {
			lastSelection = ""
			_, lastVersion = e.PreviewFrame()
			e.setRGBState(true, "Choose at least one detected device.", "", devices)
		} else {
			jpeg, version := e.PreviewFrame()
			due := time.Duration(cfg.UpdateMs) * time.Millisecond
			if due < 500*time.Millisecond { due = 1200*time.Millisecond }
			if len(jpeg) > 0 && version > 0 && (version != lastVersion || selectionKey != lastSelection) && time.Since(lastUpdate) >= due {
				r, g, b, err := rgb.SampleJPEG(jpeg)
				if err != nil {
					lastVersion, lastSelection, lastUpdate = version, selectionKey, time.Now()
					e.setRGBState(true, "Can't read current wallpaper frame: "+err.Error(), "", devices)
				} else {
					if lastUpdate.IsZero() {
						cr, cg, cb = float64(r), float64(g), float64(b)
					} else {
						// Gentle temporal smoothing prevents abrupt LED color jumps.
						cr = cr*0.55 + float64(r)*0.45
						cg = cg*0.55 + float64(g)*0.45
						cb = cb*0.55 + float64(b)*0.45
					}
					rr, gg, bb := uint8(cr+0.5), uint8(cg+0.5), uint8(cb+0.5)
					wanted := make(map[string]bool, len(selected))
					for _, key := range selected { wanted[key] = true }
					var failures []string
					matched := 0
					for _, d := range devices {
						if !wanted[d.Key()] || d.LEDs < 1 { continue }
						matched++
						if err := client.SetColor(d.ID, -1, d.LEDs, rr, gg, bb); err != nil {
							failures = append(failures, fmt.Sprintf("%s: %v", d.Name, err))
							break
						}
					}
					if len(failures) > 0 {
						lastAttempt = time.Now()
						closeClient()
						e.setRGBState(false, strings.Join(failures, "; "), "", nil)
					} else if matched == 0 {
						lastVersion, lastSelection, lastUpdate = version, selectionKey, time.Now()
						e.setRGBState(true, "Selected controllers are not in the current OpenRGB device list. Reselect them.", "", devices)
					} else {
						lastVersion, lastSelection, lastUpdate = version, selectionKey, time.Now()
						e.setRGBState(true, "", fmt.Sprintf("#%02X%02X%02X", rr, gg, bb), devices)
					}
				}
			}
		}

		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-e.ctx.Done():
			if !timer.Stop() { <-timer.C }
			return
		case <-e.rgbWake:
			if !timer.Stop() { select { case <-timer.C: default: } }
		case <-timer.C:
		}
	}
}

