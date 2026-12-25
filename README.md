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
- Wallpapers, animated GIFs and video playback.
- Picture fit, zoom, pan, brightness and orientation controls.
- Clock, date and system-stat widgets.
- Automatic playlists and night dimming.
- Live browser preview that streams each rendered frame instead of polling once per second.
- Independent media frame timing and USB sending, with stale-frame dropping instead of playback backlog.
- Sequence playback reuses JPEG buffers to reduce per-frame allocation and garbage-collection pressure.
- GIF frame delays preserve 10 ms timing increments; zero-delay frames use a 100 ms fallback.
- Diagnostics distinguish new media frames, keep-alive writes, average USB write time, and queue replacements.
- Wallpaper library search and rename controls.
- Wallpaper dominant-color analysis, isolated from the LCD frame-send path.
- Experimental, opt-in native ARGB output for the GIGABYTE B850 AORUS ELITE WIFI7 ICE. Requires a manual controller scan, verified calibration, explicit D_LED1/2/3 selection, and the actual LED count.
- Persists the original IT5711 LED-count baseline before output and attempts recovery after an interrupted session.
- Sends controller mode/count setup once per session; later wallpaper color updates send color packets only.
- Blocks all new color writes until an outstanding controller restore has succeeded.

## Lighting support

Native motherboard output is OFF by default. When explicitly enabled, the app uses the IT5711 controller's calibrated ARGB headers to follow the current wallpaper color. The IT5711 mode command also returns other controller lighting zones to built-in mode. Disabling sync or closing the app normally restores built-in mode and the original LED-count settings. The original count baseline is saved before the first output; after an unexpected exit, the next manual controller scan attempts recovery. If a live restore fails, new color writes remain blocked until recovery succeeds. The exact previous custom lighting effects cannot be recovered. The AIO fan LEDs follow whichever 5V ARGB header they are physically connected to. Kingston FURY Renegade DDR5 RGB is listed as compatible with GIGABYTE RGB Fusion, and Kingston confirms compatibility with GIGABYTE RGB control software. This app does not yet control the RAM because a safe, documented RAM-control interface has not been verified; no direct SPD/SMBus writes are made. See [RAM RGB compatibility status](docs/RAM-RGB-COMPATIBILITY.md). Hardware output has passed code/Windows-build checks but still requires physical verification on the user's PC. RGB work runs in a separate worker and does not share the LCD USB sender.

## Source, builds and releases

The Go source is under `lcdlite/`. GitHub Actions runs the Go test suite and builds the Windows GUI executable on pushes to `main` and pull requests. Pushing a `v*` tag also publishes the EXE and a SHA-256 checksum.

[Latest release: v0.9.3](https://github.com/aehdayb-png/thermalright-wallpaper-engine/releases/tag/v0.9.3)

No local import script or PowerShell command is needed to prepare or build the repository.
