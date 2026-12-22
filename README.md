# Thermalright Wallpaper Engine

A Windows desktop app for displaying wallpapers, GIFs, video and system widgets on compatible Thermalright AIO LCD screens.

## Verified hardware

- USB ID: `87AD:70DB`
- Driver: WinUSB
- Handshake: `PM=64`, `SUB=1`
- Panel tested: `1600×720`
- Bulk endpoints: OUT `0x01`, IN `0x81`

The Windows USB enumerator supports both `DeviceInterfaceGUIDs` (REG_MULTI_SZ) and `DeviceInterfaceGUID` (REG_SZ), with a symbolic device-path fallback.

## Rotation reference

The tested panel displayed correctly with engine rotation set to 180°. The app maps the UI's 0° selection to that engine value. Browser preview orientation is corrected independently.

## Source and releases

The Go source is under `lcdlite/`. GitHub Actions runs the Go test suite, builds a Windows GUI executable, and publishes the EXE plus a SHA-256 checksum when a `v*` release tag is created or pushed.

No local import script or PowerShell command is needed to prepare the repository.

## Build status

The source restoration is committed. The first Windows release is pending a successful GitHub Actions run.
