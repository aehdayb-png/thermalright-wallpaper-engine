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
- Optional OpenRGB synchronization: samples the current wallpaper color at a low rate and applies it to selected RGB controllers.

## Optional RGB synchronization

RGB sync is off by default. To use it, install and run OpenRGB separately, enable its local SDK server (`127.0.0.1:6742`), then enable RGB Sync in the app and select the controllers to control. OpenRGB must support the detected hardware; RAM detection may require running OpenRGB as administrator with its supported memory-access driver. The app does not install drivers or access RGB hardware directly.

Color sampling runs only while RGB sync is enabled and a controller is selected. It samples the latest already-rendered JPEG at a conservative interval, outside the LCD frame producer and USB sender. It adds no third-party Go dependency and does not change the LCD USB protocol. A motherboard ARGB header used by AIO fans appears as a zone on the motherboard controller; selecting that controller syncs its LEDs together. Turning sync off stops further updates; OpenRGB may keep the last applied color until another effect or profile is selected.

## Source, builds and releases

The Go source is under `lcdlite/`. GitHub Actions runs the Go test suite and builds the Windows GUI executable on pushes to `main` and pull requests. Pushing a `v*` tag also publishes the EXE and a SHA-256 checksum.

[Latest release: v0.7.1](https://github.com/aehdayb-png/thermalright-wallpaper-engine/releases/tag/v0.7.1)

No local import script or PowerShell command is needed to prepare or build the repository.
