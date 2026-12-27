# Thermalright Wallpaper Engine v0.9.11

## Reliable settings persistence

- Applies configuration updates to an isolated copy and publishes the new in-memory settings only after the atomic disk write succeeds.
- Deep-copies mutable configuration slices before invoking update callbacks, preventing failed callbacks from leaking partial mutations.
- Returns an API error when wallpaper selection cannot be saved.
- Saves active/playlist changes before deleting a wallpaper, and restores the prior settings if the library deletion itself fails.
- Reports when upload auto-selection cannot be persisted without hiding the successful upload.
- Logs playlist rotation save failures and avoids reloading the engine with an unsaved selection.

The LCD USB protocol, GIF playback, color grading, and native RGB controller protocol are unchanged.
