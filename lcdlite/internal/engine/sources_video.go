package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"lcdlite/internal/img"
	"lcdlite/internal/procutil"
	"lcdlite/internal/proto"
)

func videoFilter(p Params, lw, lh int) string {
	var f []string
	switch p.Fit.Mode {
	case "fit":
		f = append(f, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", lw, lh),
			fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black", lw, lh))
	case "stretch":
		f = append(f, fmt.Sprintf("scale=%d:%d", lw, lh))
	default:
		f = append(f, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase", lw, lh), fmt.Sprintf("crop=%d:%d", lw, lh))
	}
	switch p.Rot {
	case 90:
		f = append(f, "transpose=1")
	case 180:
		f = append(f, "hflip", "vflip")
	case 270:
		f = append(f, "transpose=2")
	}
	if p.Brightness < 100 {
		f = append(f, fmt.Sprintf("lutyuv=y='val*%.3f'", float64(p.Brightness)/100))
	}
	f = append(f, "format=yuvj420p")
	return strings.Join(f, ",")
}

func validateVideoOutput(frames int, stderr string, waitErr error) error {
	if waitErr != nil {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("ffmpeg failed after %d frames: %s: %w", frames, detail, waitErr)
		}
		return fmt.Errorf("ffmpeg failed after %d frames: %w", frames, waitErr)
	}
	if frames == 0 {
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return fmt.Errorf("ffmpeg produced no frames: %s", detail)
		}
		return errors.New("ffmpeg produced no frames")
	}
	return nil
}

func buildVideo(ctx context.Context, p Params) (Source, error) {
	key := p.cacheKey()
	if s, ok := openSeq(p.CacheDir, key, "video"); ok {
		return s, nil
	}
	ff := FindFFmpeg()
	if ff == "" {
		return nil, errors.New("video needs ffmpeg: run `winget install Gyan.FFmpeg` (or put ffmpeg.exe next to lcdlite.exe)")
	}
	lw, lh := p.logical()
	fps := p.FPS
	if fps < 1 {
		fps = 24
	}
	maxSec := p.MaxSec
	if maxSec < 1 {
		maxSec = 60
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-i", p.Path, "-an", "-t", strconv.Itoa(maxSec),
		"-vf", videoFilter(p, lw, lh), "-r", strconv.Itoa(fps), "-q:v", "4", "-f", "image2pipe", "-c:v", "mjpeg", "-"}
	cmd := procutil.Hide(exec.CommandContext(ctx, ff, args...))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	sw, err := newSeqWriter(p.CacheDir, key, p.W, p.H)
	if err != nil {
		cmd.Process.Kill()
		return nil, err
	}
	delay := 1000 / fps
	buf := make([]byte, 0, 1<<20)
	chunk := make([]byte, 256<<10)
	scan := 0
	frames := 0
	flush := func(jpg []byte) error {
		if len(jpg) > proto.MaxPayload {
			im, err := jpeg.Decode(bytes.NewReader(jpg))
			if err != nil {
				return err
			}
			if jpg, err = img.EncodeJPEG(im, proto.MaxPayload); err != nil {
				return err
			}
		}
		frames++
		if frames%24 == 0 {
			p.progress(fmt.Sprintf("Converting video: %d frames", frames))
		}
		return sw.add(jpg, delay)
	}
	for {
		n, rerr := stdout.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			i := bytes.Index(buf[scan:], []byte{0xFF, 0xD9})
			if i < 0 {
				scan = max(len(buf)-1, 0)
				break
			}
			end := scan + i + 2
			if err := flush(buf[:end]); err != nil {
				cmd.Process.Kill()
				sw.abort()
				return nil, err
			}
			buf = append(buf[:0], buf[end:]...)
			scan = 0
		}
		if rerr != nil {
			if rerr != io.EOF {
				cmd.Process.Kill()
				sw.abort()
				return nil, rerr
			}
			break
		}
	}
	werr := cmd.Wait()
	if ctx.Err() != nil {
		sw.abort()
		return nil, ctx.Err()
	}
	if err := validateVideoOutput(frames, stderr.String(), werr); err != nil {
		sw.abort()
		return nil, err
	}
	if err := sw.commit(); err != nil {
		return nil, err
	}
	s, ok := openSeq(p.CacheDir, key, "video")
	if !ok {
		return nil, errors.New("could not reopen video cache")
	}
	return s, nil
}

// PruneCache deletes the oldest cache files until the folder is under maxBytes.
func PruneCache(dir string, maxBytes int64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fi struct {
		path string
		size int64
		mod  time.Time
	}
	var list []fi
	var total int64
	for _, e := range ents {
		st, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		list = append(list, fi{filepath.Join(dir, e.Name()), st.Size(), st.ModTime()})
		total += st.Size()
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.Before(list[j].mod) })
	for _, f := range list {
		if total <= maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
