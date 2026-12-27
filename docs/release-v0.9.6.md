# Thermalright Wallpaper Engine v0.9.6

## Wallpaper color sync

- Replaces manual ARGB header selection and physical LED-count entry with one switch: **Match my ARGB lighting to the wallpaper**.
- Automatically checks the GIGABYTE IT5711 controller and reads its color calibration.
- Sends the wallpaper color to every supported 5V ARGB output with valid controller calibration, using the controller's supported range. Outputs without usable calibration are skipped automatically.
- Preserves controller calibration during background device discovery and re-reads it after restart/reconnection when sync was enabled.
- Keeps the Thermalright LCD playback path independent.

## Scope

- Compatible 5V ARGB devices attached to calibrated motherboard ARGB outputs follow the wallpaper color, including the AIO fan lighting when connected to one of those outputs.
- RAM lighting and separate motherboard built-in lighting zones are not controlled by this feature.
- Disabling sync restores built-in mode and the saved controller count settings. Previously selected custom effects may need to be re-selected in motherboard lighting software.

Hardware output passed automated tests and Windows build checks. Physical lighting behavior still requires verification on the target PC.
