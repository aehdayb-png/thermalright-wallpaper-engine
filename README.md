# Thermalright Wallpaper Engine

A Windows application for controlling wallpapers and media on compatible Thermalright AIO LCD screens.

## Implementation

The current implementation is written in **Go**. We are keeping Go as the project language rather than rewriting the working application in Rust.

## Current hardware support

- USB device: `VID_87AD` / `PID_70DB`
- WinUSB discovery and device opening
- LCD handshake and 1600×720 panel identification
- Frame transmission and image rotation handling

## Current status

The Go implementation has a working USB discovery fix and a UI rotation/preview correction. The preview correction still needs confirmation on the physical display before being considered fully verified.

## Why Go

Rust can produce smaller and more memory-efficient binaries, but the current Go application is already compact and working. For this USB/image-streaming utility, a rewrite would add risk without a meaningful user-visible benefit. Go remains the practical choice for development and maintenance.

## Development

The source uses Go modules. Run tests with:

```sh
go test ./...
```

Build the Windows application with the project's documented build configuration once the source tree is added.
