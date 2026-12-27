# Thermalright Wallpaper Engine v0.9.9

## Native RGB restart and reconnection recovery

- Starts the existing native RGB discovery worker with the engine.
- Keeps the worker passive while native lighting sync is disabled and no interrupted session needs recovery.
- Resumes read-only controller discovery and calibration when sync was enabled before the app closed.
- Retries discovery after controller disconnection so a reconnected controller can be probed again.
- Recovers the saved IT5711 mode/count baseline after an interrupted session even when sync is currently disabled.
- Serializes discovery against controller probes, LED output, and restore operations using the existing native controller lock.
- Adds tests for the startup discovery gate.

The change does not alter the LCD USB sender, GIF playback, or RAM RGB support. Physical restart/reconnection behavior still requires verification on the target PC.
