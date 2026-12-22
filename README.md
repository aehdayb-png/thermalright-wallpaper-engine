# Thermalright Wallpaper Engine

A Windows app for wallpapers and media on compatible Thermalright AIO LCD screens.

## Language

The application uses **Go**. For this USB/image-streaming utility, Go is a practical balance of low overhead and maintainability. Rewriting the working implementation in Rust would add risk without a demonstrated performance need.

## Verified hardware

- USB ID: `87AD:70DB`
- Driver: WinUSB
- Handshake: `PM=64`, `SUB=1`
- Panel: `1600×720`
- Bulk endpoints: OUT `0x01`, IN `0x81`

The Windows USB enumerator handles both `DeviceInterfaceGUIDs` (REG_MULTI_SZ) and `DeviceInterfaceGUID` (REG_SZ), with a fallback to the registered symbolic device path.

## Rotation reference

The tested panel displayed correctly with engine rotation set to 180°. The app maps the UI's 0° selection to that engine value. Browser preview orientation is corrected independently using CSS.

## Import the full source and publish a release

1. Download the source archive and `import-and-release.ps1` from this repository's companion instructions.
2. Run the script in PowerShell, passing the downloaded ZIP path:
   `powershell -ExecutionPolicy Bypass -File .\import-and-release.ps1 -ArchivePath "$HOME\Downloads\lcdlite-preview-fixed-src.zip"`
3. The script clones this repository, replaces the partial `lcdlite` folder with the complete source tree, commits and pushes it, then pushes tag `v0.1.0`.
4. GitHub Actions runs `go test ./...`, builds a Windows GUI executable with Go 1.24, and publishes the EXE plus SHA-256 checksum as a GitHub Release.

The release is published only if tests and the Windows build both succeed.

## Current status

The repository currently contains a partial source import and release automation. The full source tree and first EXE release are not published yet; the import script completes that step from the supplied source archive.
