# Thermalright Wallpaper Engine v0.9.7

## Faster, steadier GIF lighting match

- Samples up to eight representative frames spread across the GIF's total playback duration.
- Builds one representative color-grade palette from those frames and stores it in the GIF sequence cache.
- Uses that same color for the whole animation instead of repeatedly decoding preview JPEGs and chasing individual frames.
- Reuses the cached palette when the GIF is opened again.
- Applies a newly selected GIF's palette on the next RGB hardware tick (about 250 ms), without changing GIF playback timing or LCD frame sending.
- Shows a **GIF palette** status in the Lighting page when this mode is active.

The RAM lighting path is still separate from the motherboard ARGB header path and is not enabled by this release.
