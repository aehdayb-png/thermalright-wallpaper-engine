package engine

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lcdlite/internal/img"
	"lcdlite/internal/persist"
	"lcdlite/internal/procutil"
)

// Item is one wallpaper in the library.
type Item struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	File  string `json:"file"`
	Kind  string `json:"kind"` // image, gif, video
	W     int    `json:"w"`
	H     int    `json:"h"`
	Added int64  `json:"added"`
	Thumb bool   `json:"thumb"`
}

type Library struct {
	mu    sync.Mutex
	dir   string
	items []Item
}

var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true}
	videoExts = map[string]bool{".mp4": true, ".mkv": true, ".webm": true, ".avi": true, ".mov": true, ".m4v": true, ".wmv": true}
	// formats Go cannot decode but ffmpeg can turn into PNG on import
	convertExts = map[string]bool{".webp": true, ".bmp": true, ".avif": true, ".tif": true, ".tiff": true, ".heic": true, ".jfif": true}
)

const maxUpload = 3 << 30 // 3 GiB

func OpenLibrary(dir string) (*Library, error) {
	for _, d := range []string{"files", "thumbs"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	l := &Library{dir: dir}
	metaPath := filepath.Join(dir, "library.json")
	b, err := os.ReadFile(metaPath)
	if err == nil {
		if decodeErr := json.Unmarshal(b, &l.items); decodeErr != nil {
			backup, backupErr := backupCorruptLibrary(metaPath)
			if backupErr != nil {
				return nil, fmt.Errorf("wallpaper library is corrupt (%v) and could not be backed up: %w", decodeErr, backupErr)
			}
			log.Printf("wallpaper library is corrupt; moved it to %s and started an empty library: %v", backup, decodeErr)
			l.items = []Item{}
			if err := l.saveLocked(); err != nil {
				return nil, fmt.Errorf("save empty wallpaper library after recovery: %w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read wallpaper library: %w", err)
	}
	// drop entries whose file vanished
	keep := l.items[:0]
	for _, it := range l.items {
		if _, err := os.Stat(l.Path(it)); err == nil {
			keep = append(keep, it)
		}
	}
	l.items = keep
	return l, nil
}


// backupCorruptLibrary preserves damaged metadata before the library is reset.
func backupCorruptLibrary(path string) (string, error) {
	backup := path + ".bad"
	for i := 1; ; i++ {
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			break
		} else if err != nil {
			return "", err
		}
		backup = fmt.Sprintf("%s.bad.%d", path, i)
	}
	if err := os.Rename(path, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// saveLocked atomically replaces library.json. The caller must hold l.mu.
func (l *Library) saveLocked() error {
	b, err := json.MarshalIndent(l.items, "", "  ")
	if err != nil {
		return err
	}
	return persist.Write(filepath.Join(l.dir, "library.json"), b, 0o600)
}

func (l *Library) List() []Item {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Item(nil), l.items...)
}

func (l *Library) Get(id string) (Item, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, it := range l.items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

func (l *Library) Path(it Item) string { return filepath.Join(l.dir, "files", it.File) }
func (l *Library) ThumbPath(id string) string {
	return filepath.Join(l.dir, "thumbs", id+".jpg")
}

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Add stores an uploaded file. name is the original file name.
func (l *Library) Add(name string, r io.Reader) (Item, error) {
	ext := strings.ToLower(filepath.Ext(name))
	kind := ""
	switch {
	case ext == ".gif":
		kind = "gif"
	case imageExts[ext]:
		kind = "image"
	case videoExts[ext]:
		kind = "video"
	case convertExts[ext]:
		kind = "convert"
	default:
		return Item{}, fmt.Errorf("unsupported file type %q (use PNG, JPG, GIF or a video; WebP/BMP need ffmpeg)", ext)
	}
	if (kind == "video" || kind == "convert") && FindFFmpeg() == "" {
		return Item{}, errors.New("this file type needs ffmpeg: run `winget install Gyan.FFmpeg` or put ffmpeg.exe next to lcdlite.exe, then retry")
	}
	id := newID()
	file := id + ext
	dst := filepath.Join(l.dir, "files", file)
	f, err := os.Create(dst)
	if err != nil {
		return Item{}, err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxUpload+1))
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil || n > maxUpload {
		os.Remove(dst)
		if err == nil {
			err = errors.New("file larger than 3 GiB")
		}
		return Item{}, err
	}
	it := Item{ID: id, Name: strings.TrimSuffix(filepath.Base(name), ext), File: file, Kind: kind, Added: time.Now().Unix()}
	if kind == "convert" {
		png := filepath.Join(l.dir, "files", id+".png")
		if out, err := procutil.Hide(exec.Command(FindFFmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", dst, "-frames:v", "1", png)).CombinedOutput(); err != nil {
			os.Remove(dst)
			os.Remove(png)
			return Item{}, fmt.Errorf("ffmpeg could not convert the image: %s", strings.TrimSpace(string(out)))
		}
		os.Remove(dst)
		it.File, it.Kind = id+".png", "image"
	}
	if err := l.makeThumb(&it); err != nil {
		os.Remove(l.Path(it))
		return Item{}, err
	}
	l.mu.Lock()
	l.items = append(l.items, it)
	if err := l.saveLocked(); err != nil {
		l.items = l.items[:len(l.items)-1]
		l.mu.Unlock()
		_ = os.Remove(l.Path(it))
		_ = os.Remove(l.ThumbPath(it.ID))
		return Item{}, fmt.Errorf("save wallpaper library: %w", err)
	}
	l.mu.Unlock()
	return it, nil
}

func (l *Library) makeThumb(it *Item) error {
	var im image.Image
	p := l.Path(*it)
	switch it.Kind {
	case "image", "gif":
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		if it.Kind == "gif" {
			if _, err := inspectGIF(f); err != nil {
				return fmt.Errorf("GIF rejected by resource limits: %w", err)
			}
			if _, err := f.Seek(0, 0); err != nil {
				return fmt.Errorf("rewind GIF for thumbnail: %w", err)
			}
			// A thumbnail only needs the first image. DecodeAll would allocate
			// every animation frame before playback has even been requested.
			im, err = gif.Decode(f)
			if err != nil {
				return fmt.Errorf("could not decode GIF thumbnail: %w", err)
			}
		} else {
			im, _, err = image.Decode(f)
			if err != nil {
				return fmt.Errorf("could not decode image: %w", err)
			}
		}
	case "video":
		tmp := filepath.Join(l.dir, "thumbs", it.ID+"_raw.jpg")
		defer os.Remove(tmp)
		if err := procutil.Hide(exec.Command(FindFFmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-ss", "1", "-i", p, "-frames:v", "1", "-q:v", "4", tmp)).Run(); err != nil {
			// very short clip: retry from the start
			if err := procutil.Hide(exec.Command(FindFFmpeg(), "-hide_banner", "-loglevel", "error", "-y", "-i", p, "-frames:v", "1", "-q:v", "4", tmp)).Run(); err != nil {
				return nil // no thumbnail, still usable
			}
		}
		f, err := os.Open(tmp)
		if err != nil {
			return nil
		}
		defer f.Close()
		if im, _, err = image.Decode(f); err != nil {
			return nil
		}
	}
	if im == nil {
		return nil
	}
	it.W, it.H = im.Bounds().Dx(), im.Bounds().Dy()
	rgba := img.ToRGBA(im)
	tw := 360
	th := tw * it.H / max(it.W, 1)
	if th < 1 {
		th = 1
	}
	small := img.Resample(rgba, rgba.Bounds(), tw, th)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 72}); err != nil {
		return err
	}
	if err := os.WriteFile(l.ThumbPath(it.ID), buf.Bytes(), 0o644); err != nil {
		return err
	}
	it.Thumb = true
	return nil
}

func (l *Library) Delete(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, it := range l.items {
		if it.ID == id {
			previous := append([]Item(nil), l.items...)
			l.items = append(l.items[:i], l.items[i+1:]...)
			if err := l.saveLocked(); err != nil {
				l.items = previous
				return fmt.Errorf("save wallpaper library: %w", err)
			}
			_ = os.Remove(l.Path(it))
			_ = os.Remove(l.ThumbPath(id))
			return nil
		}
	}
	return errors.New("no such wallpaper")
}

func (l *Library) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("wallpaper name cannot be empty")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.items {
		if l.items[i].ID == id {
			oldName := l.items[i].Name
			l.items[i].Name = name
			if err := l.saveLocked(); err != nil {
				l.items[i].Name = oldName
				return fmt.Errorf("save wallpaper library: %w", err)
			}
			return nil
		}
	}
	return errors.New("no such wallpaper")
}

var (
	ffMu   sync.Mutex
	ffPath string
)

// FindFFmpeg locates ffmpeg (next to the exe, in PATH, or the WinGet link folder).
// A missing executable is not cached, so installing FFmpeg while the app is open works.
func FindFFmpeg() string {
	ffMu.Lock()
	defer ffMu.Unlock()
	if ffPath != "" {
		if st, err := os.Stat(ffPath); err == nil && !st.IsDir() {
			return ffPath
		}
		ffPath = ""
	}
	name := "ffmpeg"
	if os.PathSeparator == '\\' {
		name = "ffmpeg.exe"
	}
	var cands []string
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), name))
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		cands = append(cands, filepath.Join(la, "Microsoft", "WinGet", "Links", name))
	}
	for _, candidate := range cands {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			ffPath = candidate
			return ffPath
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		ffPath = p
	}
	return ffPath
}
