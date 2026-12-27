# Thermalright Wallpaper Engine

A Windows desktop app written in Go for displaying wallpapers, GIFs, video and system widgets on compatible Thermalright AIO LCD screens.

## Verified hardware

- USB ID: `87AD:70DB`
- Driver: WinUSB
- Handshake: `PM=64`, `SUB=1`
- Panel tested: `1600×720`
- Bulk endpoints: OUT `0x01`, IN `0x81`

The Windows USB enumerator supports both `DeviceInterfaceGUIDs` (REG_MULTI_SZ) and `DeviceInterfaceGUID` (REG_SZ), with a symbolic device-path fallback.

## Rotation reference

The tested panel displayed correctly with engine rotation set to 180°. The app maps the UI's 0° selection to that engine value. Browser preview orientation is corrected independently.

## Features

- Native Windows tray app for compatible Thermalright LCD panels.
- Wallpapers, animated GIFs and video playback. GIF imports are structurally checked against canvas, frame-count and total decoded-frame-pixel budgets before decoding; thumbnails decode only the first frame.
- Picture fit, zoom, pan, brightness and orientation controls.
- Clock, date and system-stat widgets.
- Automatic playlists and night dimming.
- Live browser preview that streams each rendered frame instead of polling once per second.
- Independent media frame timing and USB sending, with stale-frame dropping instead of playback backlog.
- Sequence playback reuses JPEG buffers to reduce per-frame allocation and garbage-collection pressure.
- GIF frame delays preserve 10 ms timing increments; zero-delay frames use a 100 ms fallback. GIF structure is preflighted before full decode, with bounds on canvas size, frame count and cumulative decoded frame pixels.
- Diagnostics distinguish new media frames, keep-alive writes, average USB write time, and queue replacements.
- Wallpaper library search and rename controls.
- GIF color grading is sampled from up to eight representative frames when the animation is built, weighted by display duration, then cached as one stable palette. Samples are grouped in perceptual OKLab hue families, near-black pixels are ignored, and the winning family is averaged for the LED color. RGB lighting does not decode or follow every playing GIF frame.
- Opt-in wallpaper color sync for all controller-calibrated GIGABYTE IT5711 5V ARGB outputs. The controller is checked automatically while sync is enabled or interrupted-session recovery is pending; no connector selection or physical LED counting is required.
- Configuration updates are committed in memory only after the atomic settings-file write succeeds; wallpaper selection, deletion, upload auto-selection and playlist rotation report persistence failures.\n- Persists the original IT5711 LED-count baseline before output and attempts recovery after an interrupted session, app restart, or controller reconnection.
- Sends controller mode/count setup once per session; later wallpaper color updates send color packets only.
- Blocks all new color writes until an outstanding controller restore has succeeded.

## Lighting support

Native motherboard output is OFF by default. Turn on one switch to sync the wallpaper color to all controller-calibrated 5V ARGB headers. For GIFs, the app samples up to eight frames spread across the full animation duration, weights long-displayed frames fairly, ignores near-black pixels, and groups the remaining samples into perceptual OKLab hue families. It averages the most common family into one steady LED color, handles hue boundaries smoothly, and caches that result; it does not track individual animation frames. The app reads the IT5711 controller's calibration automatically and uses its full supported range; users do not select a connector or enter a physical LED count. Any compatible ARGB device attached to those headers follows the wallpaper, including AIO fan lighting. Unused headers have no LEDs to display the data. The IT5711 mode command temporarily takes over effects on those headers. Disabling sync or closing the app normally restores built-in mode and the original controller count settings; the exact previous custom effects cannot be recovered and may need to be reselected in motherboard lighting software. The motherboard's separate built-in lighting zones and Kingston FURY Renegade DDR5 RGB are not controlled by this ARGB-header feature. RAM support requires a separate verified interface; no direct SPD/SMBus writes are made. See [RAM RGB compatibility status](docs/RAM-RGB-COMPATIBILITY.md). Hardware output has passed code/Windows-build checks but still requires physical verification on the user's PC. RGB work runs in a separate worker and does not share the LCD USB sender.

## Source, builds and releases

The Go source is under `lcdlite/`. GitHub Actions runs the Go test suite and builds the Windows GUI executable on pushes to `main`, release branches and pull requests. A `v*` tag or `release/*` branch publishes the EXE and a SHA-256 checksum.

[Latest release: v0.9.8](https://github.com/aehdayb-png/thermalright-wallpaper-engine/releases/tag/v0.9.8)

No local import script or PowerShell command is needed to prepare or build the repository.
