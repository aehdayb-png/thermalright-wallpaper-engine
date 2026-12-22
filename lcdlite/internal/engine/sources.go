package engine

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"
	"sync"
	"time"
	"lcdlite/internal/config"
	"lcdlite/internal/img"
	"lcdlite/internal/proto"
	"lcdlite/internal/sysinfo"
	_ "image/png"
)

// Source produces the frames shown on the panel.
type Source interface {
	// Preview returns the first/current frame without advancing playback.
	Preview(now time.Time) []byte
	// Next returns the frame to show now and how long until it should be called again.
	Next(now time.Time) ([]byte, time.Duration)
	Size() (w, h int) // native panel size the frames were built for
	Kind() string
	Close()
}

// Params fully describes how to build a source; two equal Sig() values give identical output.
type Params struct {
	W, H       int // native panel size
	Rot        int
	Fit        img.Fit
	Brightness int
	Widgets    []config.Widget
	Item       *Item
	Path       string
	Mtime      int64
	FileSize   int64
	CacheDir   string
	FPS        int
	MaxSec     int
	Black      bool
	Stats      func() sysinfo.Stats
	Progress   func(string)
}

func (p Params) logical() (int, int) {
	if p.Rot == 90 || p.Rot == 270 {
		return p.H, p.W
	}
	return p.W, p.H
}

func (p Params) Sig() string {
	w, _ := json.Marshal(p.Widgets)
	id := ""
	if p.Item != nil {
		id = p.Item.ID
	}
	return fmt.Sprintf("%s|%d|%d|%dx%d|r%d|%+v|b%d|%s|fps%d|max%d|black%v", id, p.Mtime, p.FileSize, p.W, p.H, p.Rot, p.Fit, p.Brightness, w, p.FPS, p.MaxSec, p.Black)
}

// cacheKey ignores widgets (they are not baked into animated media).
func (p Params) cacheKey() string {
	id := ""
	if p.Item != nil {
		id = p.Item.ID
	}
	s := fmt.Sprintf("v2|%s|%d|%d|%dx%d|r%d|%+v|b%d|fps%d|max%d", id, p.Mtime, p.FileSize, p.W, p.H, p.Rot, p.Fit, p.Brightness, p.FPS, p.MaxSec)
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:8])
}

func (p Params) progress(s string) {
	if p.Progress != nil {
		p.Progress(s)
	}
}

// Build creates a Source. Long work (GIF/video) honours ctx.
func Build(ctx context.Context, p Params) (Source, error) {
	lw, lh := p.logical()
	if p.Black {
		frame := image.NewRGBA(image.Rect(0, 0, lw, lh))
		draw.Draw(frame, frame.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
		b, err := finalize(frame, p)
		if err != nil {
			return nil, err
		}
		return &staticSource{jpeg: b, w: p.W, h: p.H, kind: "black"}, nil
	}
	if p.Item != nil && p.Item.Kind == "gif" {
		return buildGIF(ctx, p)
	}
	if p.Item != nil && p.Item.Kind == "video" {
		return buildVideo(ctx, p)
	}
	var base *image.RGBA
	if p.Item == nil {
		base = defaultBackground(lw, lh)
	} else {
		f, err := os.Open(p.Path)
		if err != nil {
			return nil, err
		}
		im, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("cannot decode %s: %w", p.Item.Name, err)
		}
		base = img.Compose(img.ToRGBA(im), lw, lh, p.Fit)
	}
	if len(p.Widgets) == 0 {
		b, err := finalize(base, p)
		if err != nil {
			return nil, err
		}
		return &staticSource{jpeg: b, w: p.W, h: p.H, kind: "image"}, nil
	}
	o := &overlaySource{p: p, base: base}
	// render once now so encoding errors surface at build time
	if _, err := o.render(time.Now()); err != nil {
		return nil, err
	}
	return o, nil
}

// finalize rotates, dims and JPEG-encodes a frame. frame may be modified.
func finalize(frame *image.RGBA, p Params) ([]byte, error) {
	out := img.Rotate(frame, p.Rot)
	img.Dim(out, p.Brightness)
	return img.EncodeJPEG(out, proto.MaxPayload)
}

func defaultBackground(w, h int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := float64(x)/float64(w)*0.6 + float64(y)/float64(h)*0.4
			o := y*im.Stride + x*4
			im.Pix[o] = uint8(10 + 22*t)
			im.Pix[o+1] = uint8(14 + 30*t)
			im.Pix[o+2] = uint8(32 + 70*t)
			im.Pix[o+3] = 255
		}
	}
	return im
}

// ---- static ---------------------------------------------------------------

type staticSource struct {
	jpeg []byte
	w, h int
	kind string
}

func (s *staticSource) Preview(time.Time) []byte              { return s.jpeg }
func (s *staticSource) Next(time.Time) ([]byte, time.Duration) { return s.jpeg, time.Hour }
func (s *staticSource) Size() (int, int)                       { return s.w, s.h }
func (s *staticSource) Kind() string                           { return s.kind }
func (s *staticSource) Close()                                 {}

// ---- overlay --------------------------------------------------------------

type overlaySource struct {
	p       Params
	base    *image.RGBA
	mu      sync.Mutex
	lastSig string
	last    []byte
}

func (o *overlaySource) Size() (int, int) { return o.p.W, o.p.H }
func (o *overlaySource) Kind() string     { return "overlay" }
func (o *overlaySource) Close()           {}

func (o *overlaySource) Preview(now time.Time) []byte {
	b, _ := o.render(now)
	return b
}

func (o *overlaySource) Next(now time.Time) ([]byte, time.Duration) {
	b, err := o.render(now)
	if err != nil || b == nil {
		o.mu.Lock()
		b = o.last
		o.mu.Unlock()
	}
	return b, time.Second
}

func (o *overlaySource) render(now time.Time) ([]byte, error) {
	var st sysinfo.Stats
	if o.p.Stats != nil {
		st = o.p.Stats()
	} else {
		st = sysinfo.Stats{CPU: -1, RAM: -1, GPU: -1, GPUTemp: -1}
	}
	texts := WidgetTexts(o.p.Widgets, st, now)
	sig := strings.Join(texts, "\x00")
	o.mu.Lock()
	defer o.mu.Unlock()
	if sig == o.lastSig && o.last != nil {
		return o.last, nil
	}
	lw, lh := o.p.logical()
	frame := img.Clone(o.base)
	DrawWidgets(frame, o.p.Widgets, texts, lw, lh)
	b, err := finalize(frame, o.p)
	if err != nil {
		return nil, err
	}
	o.lastSig, o.last = sig, b
	return b, nil
}
