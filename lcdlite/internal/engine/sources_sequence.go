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
	"sync"
	"time"
	"lcdlite/internal/img"
)

type seqFrame struct {
	Off     int64 `json:"off"`
	Len     int   `json:"len"`
	DelayMs int   `json:"delay"`
}
type seqIndex struct {
	W      int        `json:"w"`
	H      int        `json:"h"`
	Frames []seqFrame `json:"frames"`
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
	tmp := filepath.Join(cacheDir, key+".seq.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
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
	key := p.cacheKey()
	if s, ok := openSeq(p.CacheDir, key, "gif"); ok {
		return s, nil
	}
	f, err := os.Open(p.Path)
	if err != nil {
		return nil, err
	}
	g, err := gif.DecodeAll(f)
	f.Close()
	if err != nil || len(g.Image) == 0 {
		return nil, fmt.Errorf("cannot decode GIF: %v", err)
	}
	cw, ch := g.Config.Width, g.Config.Height
	if cw == 0 || ch == 0 {
		cw, ch = g.Image[0].Bounds().Dx(), g.Image[0].Bounds().Dy()
	}
	lw, lh := p.logical()
	canvas := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	n := len(g.Image)
	out := make([][]byte, n)
	errs := make([]error, n)
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, fr := range g.Image {
		if ctx.Err() != nil {
			break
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
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, snap *image.RGBA) {
			defer wg.Done()
			defer func() { <-sem }()
			base := img.Compose(snap, lw, lh, p.Fit)
			out[i], errs[i] = finalize(base, p)
		}(i, snap)
		p.progress(fmt.Sprintf("Encoding GIF %d/%d", i+1, n))
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sw, err := newSeqWriter(p.CacheDir, key, p.W, p.H)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if errs[i] != nil {
			sw.abort()
			return nil, errs[i]
		}
		delay := 0
		if i < len(g.Delay) {
			delay = g.Delay[i]
		}
		d := int(gifFrameDuration(delay) / time.Millisecond)
		if err := sw.add(out[i], d); err != nil {
			sw.abort()
			return nil, err
		}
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
