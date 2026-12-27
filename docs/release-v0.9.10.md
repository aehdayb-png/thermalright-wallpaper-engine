# Thermalright Wallpaper Engine v0.9.10

## Bounded GIF import and playback decoding

- Scans GIF block structure and dimensions before allocating decoded image frames.
- Rejects zero-sized or oversized canvases, frames outside the logical canvas, and animations above the 1,200-frame limit.
- Adds a 160-million cumulative decoded-frame-pixel budget to prevent animations with many large frames from exhausting memory.
- Checks truncated extension blocks, image descriptors, color tables, and frame data before decoding.
- Builds library thumbnails from the first GIF image only instead of decoding every animation frame.
- Keeps post-decode validation in the playback builder as a second defensive check.

Normal GIF playback and whole-animation color grading are unchanged for files within the limits. The LCD USB sender and RGB output are not modified by this release.
