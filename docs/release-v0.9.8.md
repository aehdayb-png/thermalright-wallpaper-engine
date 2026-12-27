# Thermalright Wallpaper Engine v0.9.8

## More accurate wallpaper color grading

- Keeps the v0.9.7 approach of sampling up to eight representative GIF frames across the full animation duration, weighted by how long each frame is displayed.
- Converts sampled sRGB pixels to perceptual OKLab before color grouping, instead of selecting one small RGB cube bucket.
- Groups samples by perceptual hue family, independent of lightness, and combines adjacent hue sectors so similar shades are not split by arbitrary bin boundaries.
- Ignores near-black pixels when selecting the ambient color so large dark backgrounds do not overpower visible colors.
- Keeps neutral/monochrome colors eligible; a small vivid accent cannot override a much larger neutral image.
- Uses a stable black result for an all-dark GIF instead of reverting to frame-by-frame sampling.
- Averages the winning perceptual color family and converts it back to sRGB for the motherboard ARGB controller.
- Invalidates the previous GIF palette cache so existing wallpapers are recalculated with the corrected method.

The cached color remains fixed during GIF playback. The RAM lighting path is separate and is not changed by this release.
