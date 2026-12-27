package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"time"
	"lcdlite/internal/img"
	"lcdlite/internal/rgb"
)

type seqFrame struct {
	Off     int64 `json:"off"`
	Len     int   `json:"len"`
	DelayMs int   `json:"delay"`
}
type seqIndex struct {
	W              int        `json:"w"`
	H              int        `json:"h"`
	Frames         []seqFrame `json:"frames"`
	PaletteColor   [3]uint8   `json:"paletteColor,omitempty"`
	HasPaletteColor bool      `json:"hasPaletteColor,omitempty"`
}

type seqSource struct {
	f    *os.File
	idx  seqIndex
	i    int
	kind string
	buf  []byte
}

func (s *seqSource) Size() (int, int) { return s.idx.W, s.idx.H }
func (s *seqSource) Kind() string     { return s.kind }
func (s *seqSource) Close()           { _ = s.f.Close() }

// PaletteColor exposes the one-time GIF color grade to the RGB worker.
// Video sequences intentionally do not advertise a fixed palette.
func (s *seqSource) PaletteColor() ([3]uint8, bool) {
	if s.kind != "gif" || !s.idx.HasPaletteColor {
		return [3]uint8{}, false
	}
	return s.idx.PaletteColor, true
}

func (s *seqSource) read(fr seqFrame) []byte {
	if cap(s.buf) < fr.Len {
		s.buf = make([]byte, fr.Len)
	} else {
		s.buf = s.buf[:fr.Len]
	}
	n, err := s.f.ReadAt(s.buf, fr.Off)
	if err != nil || n != fr.Len {
		return nil
	}
	return s.buf
}

func (s *seqSource) Preview(time.Time) []byte {
	if len(s.idx.Frames) == 0 {
		return nil
	}
	return s.read(s.idx.Frames[0])
}

func (s *seqSource) Next(time.Time) ([]byte, time.Duration) {
	if len(s.idx.Frames) == 0 {
		return nil, time.Second
	}
	fr := s.idx.Frames[s.i]
	s.i = (s.i + 1) % len(s.idx.Frames)
	return s.read(fr), time.Duration(fr.DelayMs) * time.Millisecond
}

func openSeq(cacheDir, key, kind string) (Source, bool) {
	b, err := os.ReadFile(filepath.Join(cacheDir, key+".json"))
	if err != nil {
		return nil, false
	}
	var idx seqIndex
	if json.Unmarshal(b, &idx) != nil || len(idx.Frames) == 0 {
		return nil, false
	}
	f, err := os.Open(filepath.Join(cacheDir, key+".seq"))
	if err != nil {
		return nil, false
	}
	return &seqSource{f: f, idx: idx, kind: kind}, true
}

type seqWriter struct {
	f      *os.File
	tmp    string
	final  string
	idxTmp string
	idx    seqIndex
	off    int64
}

func newSeqWriter(cacheDir, key string, w, h int) (*seqWriter, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(cacheDir, key+".seq-*.tmp")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	return &seqWriter{f: f, tmp: tmp, final: filepath.Join(cacheDir, key+".seq"), idxTmp: filepath.Join(cacheDir, key+".json"), idx: seqIndex{W: w, H: h}}, nil
}

func (s *seqWriter) add(jpg []byte, delayMs int) error {
	if _, err := s.f.Write(jpg); err != nil {
		return err
	}
	s.idx.Frames = append(s.idx.Frames, seqFrame{Off: s.off, Len: len(jpg), DelayMs: delayMs})
	s.off += int64(len(jpg))
	return nil
}

func (s *seqWriter) abort() { s.f.Close(); os.Remove(s.tmp) }

func (s *seqWriter) commit() error {
	if err := s.f.Close(); err != nil {
		return err
	}
	if err := os.Rename(s.tmp, s.final); err != nil {
		return err
	}
	b, _ := json.Marshal(s.idx)
	return os.WriteFile(s.idxTmp, b, 0o644) // index written last: its presence means "complete"
}

// gifFrameDuration converts the GIF delay unit (1/100 s) to playback time.
// A zero delay is treated as the common 100 ms default; non-zero delays are
// preserved down to the format's 10 ms granularity.
func gifFrameDuration(delay int) time.Duration {
	if delay <= 0 {
		return 100 * time.Millisecond
	}
	d := time.Duration(delay) * 10 * time.Millisecond
	if d < 10*time.Millisecond {
		d = 10 * time.Millisecond
	}
	return d
}

func buildGIF(ctx context.Context, p Params) (Source, error) {
	// Keep the palette-enabled GIF cache separate from older frame caches that
	// do not contain the current perceptual whole-animation color profile.
	key := p.cacheKey() + "-palette2"
	if s, ok := openSeq(p.CacheDir, key, "gif"); ok {
		return s, nil
	}
	f, err := os.Open(p.Path)
	if err != nil {
		return nil, err
	}
	structure, err := inspectGIF(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("GIF rejected by resource limits: %w", err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		return nil, fmt.Errorf("rewind GIF after validation: %w", err)
	}
	g, decodeErr := gif.DecodeAll(f)
	closeErr := f.Close()
	if decodeErr != nil {
		return nil, fmt.Errorf("cannot decode GIF: %w", decodeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close GIF after decoding: %w", closeErr)
	}
	if g == nil || len(g.Image) == 0 {
		return nil, fmt.Errorf("cannot decode GIF: no image frames")
	}
	cw, ch := g.Config.Width, g.Config.Height
	if cw == 0 || ch == 0 {
		cw, ch = g.Image[0].Bounds().Dx(), g.Image[0].Bounds().Dy()
	}
	// Keep post-decode checks as defense in depth in case the standard
	// decoder's interpretation ever differs from the structural preflight.
	if len(g.Image) > maxGIFFrames || len(g.Image) != structure.Frames {
		return nil, fmt.Errorf("decoded GIF frame count does not match validated structure")
	}
	if int64(cw)*int64(ch) > maxGIFCanvasPixels || cw != structure.Width || ch != structure.Height {
		return nil, fmt.Errorf("decoded GIF canvas does not match validated dimensions")
	}
	var decodedPixels int64
	for i, frame := range g.Image {
		bounds := frame.Bounds()
		decodedPixels += int64(bounds.Dx()) * int64(bounds.Dy())
		if bounds.Min.X < 0 || bounds.Min.Y < 0 || bounds.Max.X > cw || bounds.Max.Y > ch {
			return nil, fmt.Errorf("decoded GIF frame %d extends beyond its canvas", i+1)
		}
	}
	if decodedPixels > maxGIFDecodedFramePixels || decodedPixels != structure.DecodedPixels {
		return nil, fmt.Errorf("decoded GIF frame data exceeds validated resource limits")
	}
	lw, lh := p.logical()
	canvas := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	paletteFrameWeights := gifPaletteFrameWeights(g.Delay, len(g.Image), 8)
	palette := &rgb.PaletteSampler{}
	sw, err := newSeqWriter(p.CacheDir, key, p.W, p.H)
	if err != nil {
		return nil, err
	}
	for i, fr := range g.Image {
		if err := ctx.Err(); err != nil {
			sw.abort()
			return nil, err
		}
		var prev *image.RGBA
		if i < len(g.Disposal) && g.Disposal[i] == gif.DisposalPrevious {
			prev = img.Clone(canvas)
		}
		draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
		snap := img.Clone(canvas)
		if i < len(g.Disposal) {
			switch g.Disposal[i] {
			case gif.DisposalBackground:
				draw.Draw(canvas, fr.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
			case gif.DisposalPrevious:
				if prev != nil {
					copy(canvas.Pix, prev.Pix)
				}
			}
		}
		base := img.Compose(snap, lw, lh, p.Fit)
		for sample := 0; sample < paletteFrameWeights[i]; sample++ {
			palette.Add(base)
		}
		jpg, err := finalize(base, p)
		if err != nil {
			sw.abort()
			return nil, err
		}
		delay := 0
		if i < len(g.Delay) {
			delay = g.Delay[i]
		}
		d := int(gifFrameDuration(delay) / time.Millisecond)
		if err := sw.add(jpg, d); err != nil {
			sw.abort()
			return nil, err
		}
		p.progress(fmt.Sprintf("Encoding GIF %d/%d", i+1, len(g.Image)))
	}
	if selected, ok := palette.Color(); ok {
		sw.idx.PaletteColor = selected
		sw.idx.HasPaletteColor = true
	}
	if err := sw.commit(); err != nil {
		return nil, err
	}
	s, ok := openSeq(p.CacheDir, key, "gif")
	if !ok {
		return nil, errors.New("could not reopen GIF cache")
	}
	return s, nil
}


// gifPaletteFrameMask chooses at most maxSamples frames spread evenly across
// the animation's playback time. It does not depend on frame rate, so a
// 20 ms frame and a 2 s frame are represented fairly in the overall palette.
func gifPaletteFrameWeights(delays []int, frameCount, maxSamples int) []int {
	weights := make([]int, frameCount)
	if frameCount <= 0 || maxSamples <= 0 {
		return weights
	}
	sampleCount := frameCount
	if sampleCount > maxSamples {
		sampleCount = maxSamples
	}
	durations := make([]time.Duration, frameCount)
	var total time.Duration
	for i := 0; i < frameCount; i++ {
		delay := 0
		if i < len(delays) {
			delay = delays[i]
		}
		durations[i] = gifFrameDuration(delay)
		total += durations[i]
	}
	if total <= 0 {
		for sample := 0; sample < sampleCount; sample++ {
			index := sample * (frameCount - 1) / max(sampleCount-1, 1)
			weights[index]++
		}
		return weights
	}

	frameIndex := 0
	var frameStart time.Duration
	for sample := 0; sample < sampleCount; sample++ {
		// Sample the middle of each equal-duration slice of the full loop.
		// Repeated hits are retained as weights, so a long-lived frame
		// contributes in proportion to how much of the GIF runtime it occupies.
		target := total * time.Duration(2*sample+1) / time.Duration(2*sampleCount)
		for frameIndex < frameCount-1 && target >= frameStart+durations[frameIndex] {
			frameStart += durations[frameIndex]
			frameIndex++
		}
		weights[frameIndex]++
	}
	return weights
}
