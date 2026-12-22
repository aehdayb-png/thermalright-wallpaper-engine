# Thermalright Wallpaper Engine

A Windows application for controlling wallpapers and media on compatible Thermalright AIO LCD screens.

## Implementation

The application is written in **Go**. Go remains the practical choice for this USB/image-streaming utility: the existing implementation is working, and a Rust rewrite would add risk without a meaningful user-visible benefit.

## Hardware verified during development

- USB device: `VID_87AD` / `PID_70DB`
- Driver: WinUSB
- Handshake: `PM=64`, `SUB=1`
- Panel resolution: `1600×720`
- Bulk endpoints: OUT `0x01` / IN `0x81`

The Windows enumerator supports both `DeviceInterfaceGUIDs` (REG_MULTI_SZ) and `DeviceInterfaceGUID` (REG_SZ), with a fallback to the registered symbolic device path.

## Rotation reference

For the tested panel, the physical output was correct with an engine rotation of 180°. The UI maps its 0° selection to that output orientation. The browser preview has a separate CSS 180° correction; preview and panel orientation must be validated independently.

## Repository status

The Go source import is in progress. The files currently committed are a partial source snapshot and **are not yet a complete buildable tree**. The remaining image-processing sources, embedded font assets, and related support files must be committed before running the build.

## Development

Once the full source tree is present:

```sh
go test ./...
```

Build configuration and release packaging will be added after the source import is complete.
