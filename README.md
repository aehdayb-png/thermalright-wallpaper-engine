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
- A dedicated Lighting panel that clearly reports the current native RGB detection status. Detection and color writes are paused until the controller protocol is independently validated.

## Lighting support

The Lighting page currently performs read-only detection of the Gigabyte IT5711 controller. It does not yet change LED colors. AIO fans connected to a motherboard ARGB header are controlled through the motherboard header; Kingston FURY RGB RAM output remains disabled until a safe native control method is verified. LCD playback and preview do not depend on RGB detection.

## Source, builds and releases

The Go source is under `lcdlite/`. GitHub Actions runs the Go test suite and builds the Windows GUI executable on pushes to `main` and pull requests. Pushing a `v*` tag also publishes the EXE and a SHA-256 checksum.

[Latest release: v0.8.0](https://github.com/aehdayb-png/thermalright-wallpaper-engine/releases/tag/v0.8.0)

No local import script or PowerShell command is needed to prepare or build the repository.
