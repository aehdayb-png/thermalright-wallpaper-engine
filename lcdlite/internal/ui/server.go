// Package ui serves the control page and its JSON API on 127.0.0.1 only.
package ui

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"reflect"
	"path/filepath"
	"strings"
	"time"

	"lcdlite/internal/config"
	"lcdlite/internal/engine"
)

//go:embed web/index.part*.html
var webFS embed.FS

type Server struct {
	E            *engine.Engine
	Port         int
	Quit         func()
	Autostart    func() bool
	SetAutostart func(bool) error
}

type view struct {
	Config    config.Config `json:"config"`
	Items     []engine.Item `json:"items"`
	Status    engine.Status `json:"status"`
	Autostart bool          `json:"autostart"`
	Version   string        `json:"version"`
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	api := func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, s.guard(h)) }
	api("/api/state", s.state)
	api("/api/status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.E.Status()) })
	api("/api/rgb/scan", s.rgbScan)
	api("/api/config", s.setConfig)
	api("/api/upload", s.upload)
	api("/api/active", s.active)
	api("/api/delete", s.del)
	api("/api/rename", s.rename)
	api("/api/thumb/", s.thumb)
	api("/api/preview.jpg", s.preview)
	api("/api/preview.mjpg", s.previewStream)
	api("/api/diag", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, s.E.Diagnostics())
	})
	api("/api/autostart", s.autostart)
	api("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
		go s.Quit()
	})
	return s.hostCheck(mux)
}

// hostCheck defeats DNS-rebinding: only 127.0.0.1/localhost with our port are served.
func (s *Server) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, err := net.SplitHostPort(r.Host)
		if err != nil || (host != "127.0.0.1" && host != "localhost") || port != fmt.Sprint(s.Port) {
			http.Error(w, "bad host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) token() string { return s.E.Cfg.Get().Token }

func (s *Server) authed(r *http.Request) bool {
	c, err := r.Cookie("lt")
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.token())) == 1
}

// guard requires the session cookie, and for POST a custom header (blocks cross-site form posts).
func (s *Server) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			http.Error(w, "unauthorized: open the page from the LCD Lite tray icon", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("X-Requested-With") != "lcdlite" {
			http.Error(w, "missing header", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if t := r.URL.Query().Get("t"); t != "" {
		if subtle.ConstantTimeCompare([]byte(t), []byte(s.token())) == 1 {
			http.SetCookie(w, &http.Cookie{Name: "lt", Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 86400 * 365})
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
	}
	if !s.authed(r) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, "<h3>LCD Lite</h3><p>Open the control page from the LCD Lite tray icon (or run lcdlite.exe again).</p>")
		return
	}
	var b []byte
	for i := 1; i <= 4; i++ {
		part, err := webFS.ReadFile(fmt.Sprintf("web/index.part%02d.html", i))
		if err != nil { http.Error(w, "control page asset missing", http.StatusInternalServerError); return }
		b = append(b, part...)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// rgbScan runs only after an authenticated, explicit button click.
// ScanNativeRGB is metadata-only and never sends HID output reports.
func (s *Server) rgbScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if err := s.E.ScanNativeRGB(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": s.E.Status()})
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	cfg := s.E.Cfg.Get()
	cfg.Token = ""
	v := view{Config: cfg, Items: s.E.Lib.List(), Status: s.E.Status(), Version: engine.Version}
	if s.Autostart != nil {
		v.Autostart = s.Autostart()
	}
	if v.Items == nil {
		v.Items = []engine.Item{}
	}
	writeJSON(w, v)
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Server) setConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	previousPlaylist := s.E.Cfg.Get().Playlist
	var incoming config.Config
	if err := json.NewDecoder(body).Decode(&incoming); err != nil {
		http.Error(w, "invalid config JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	err := s.E.Cfg.Update(func(c *config.Config) {
		keepToken, keepPort, keepActive := c.Token, c.Port, c.Active
		// Native restore metadata is engine-owned. A stale browser snapshot must
		// never clear the crash-recovery marker or replace the original counts.
		keepNativeRestorePending := c.RGB.NativeRestorePending
		keepNativeOriginalCountCodes := c.RGB.NativeOriginalCountCodes
		*c = incoming
		c.Token, c.Port, c.Active = keepToken, keepPort, keepActive
		c.RGB.NativeRestorePending = keepNativeRestorePending
		c.RGB.NativeOriginalCountCodes = keepNativeOriginalCountCodes
		switch c.FitMode {
		case "fill", "fit", "stretch":
		default:
			c.FitMode = "fill"
		}
		switch c.Rotation {
		case 0, 90, 180, 270:
		default:
			c.Rotation = 0
		}
		c.Zoom = clampF(c.Zoom, 1, 4)
		c.OffX, c.OffY = clampF(c.OffX, -1, 1), clampF(c.OffY, -1, 1)
		c.Brightness = clampI(c.Brightness, 0, 100)
		c.KeepaliveMs = clampI(c.KeepaliveMs, 200, 5000)
		c.ResW, c.ResH = clampI(c.ResW, 64, 4096), clampI(c.ResH, 64, 4096)
		c.VideoFPS = clampI(c.VideoFPS, 5, 60)
		c.VideoMaxSec = clampI(c.VideoMaxSec, 5, 600)
		c.Night.Brightness = clampI(c.Night.Brightness, 0, 100)
		c.Playlist.IntervalSec = clampI(c.Playlist.IntervalSec, 5, 86400)
		c.RGB.UpdateMs = clampI(c.RGB.UpdateMs, 500, 5000)
		if len(c.RGB.NativeHeaders) > 3 {
			c.RGB.NativeHeaders = c.RGB.NativeHeaders[:3]
		}
		for i := range c.RGB.NativeHeaders {
			c.RGB.NativeHeaders[i].LEDCount = clampI(c.RGB.NativeHeaders[i].LEDCount, 0, 256)
		}
		if len(c.RGB.Selected) > 128 { c.RGB.Selected = c.RGB.Selected[:128] }
		if len(c.Widgets) > 20 {
			c.Widgets = c.Widgets[:20]
		}
		for i := range c.Widgets {
			wd := &c.Widgets[i]
			wd.X, wd.Y = clampF(wd.X, 0, 1), clampF(wd.Y, 0, 1)
			wd.Size = clampF(wd.Size, 2, 60)
			if runes := []rune(wd.Text); len(runes) > 200 {
				wd.Text = string(runes[:200])
			}
			if wd.Align != "left" && wd.Align != "right" {
				wd.Align = "center"
			}
		}
	})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if !reflect.DeepEqual(previousPlaylist, s.E.Cfg.Get().Playlist) {
		s.E.ResetPlaylistTimer()
	}
	s.E.Reload()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	var added []engine.Item
	var errs []string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			errs = append(errs, err.Error())
			break
		}
		name := part.FileName()
		if name == "" {
			continue
		}
		it, err := s.E.Lib.Add(filepath.Base(name), part)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		added = append(added, it)
	}
	if len(added) > 0 && s.E.Cfg.Get().Active == "" {
		if err := s.E.Cfg.Update(func(c *config.Config) { c.Active = added[0].ID }); err != nil {
			errs = append(errs, fmt.Sprintf("uploaded %q but could not save it as the active wallpaper: %v", added[0].Name, err))
		} else {
			s.E.Reload()
		}
	}
	writeJSON(w, map[string]any{"added": added, "errors": errs})
}

type idBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func readID(w http.ResponseWriter, r *http.Request) (idBody, bool) {
	var b idBody
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b) != nil {
		http.Error(w, "bad request", 400)
		return b, false
	}
	return b, true
}

func (s *Server) active(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]string{"id": s.E.Cfg.Get().Active})
		return
	}
	b, ok := readID(w, r)
	if !ok {
		return
	}
	if _, found := s.E.Lib.Get(b.ID); !found && b.ID != "" {
		http.Error(w, "unknown wallpaper", 404)
		return
	}
	if err := s.E.Cfg.Update(func(c *config.Config) { c.Active = b.ID }); err != nil {
		http.Error(w, "could not save active wallpaper: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.E.ResetPlaylistTimer()
	s.E.Reload()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) del(w http.ResponseWriter, r *http.Request) {
	b, ok := readID(w, r)
	if !ok {
		return
	}

	// Persist the new active/playlist state before deleting the library item.
	// This avoids leaving saved config pointing at a file that was removed.
	items := s.E.Lib.List()
	remaining := make([]engine.Item, 0, len(items))
	found := false
	for _, item := range items {
		if item.ID == b.ID {
			found = true
			continue
		}
		remaining = append(remaining, item)
	}
	if !found {
		http.Error(w, "no such wallpaper", http.StatusNotFound)
		return
	}

	previous := s.E.Cfg.Get()
	if err := s.E.Cfg.Update(func(c *config.Config) {
		wasActive := c.Active == b.ID
		keep := make([]string, 0, len(c.Playlist.IDs))
		for _, id := range c.Playlist.IDs {
			if id != b.ID {
				keep = append(keep, id)
			}
		}
		c.Playlist.IDs = keep
		if wasActive {
			c.Active = ""
			for _, id := range c.Playlist.IDs {
				for _, item := range remaining {
					if item.ID == id {
						c.Active = id
						return
					}
				}
			}
			if len(remaining) > 0 {
				c.Active = remaining[0].ID
			}
		}
	}); err != nil {
		http.Error(w, "could not save wallpaper deletion state: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if err := s.E.Lib.Delete(b.ID); err != nil {
		rollbackErr := s.E.Cfg.Update(func(c *config.Config) {
			c.Active = previous.Active
			c.Playlist.IDs = append([]string(nil), previous.Playlist.IDs...)
		})
		if rollbackErr != nil {
			http.Error(w, fmt.Sprintf("delete failed: %v; restoring configuration also failed: %v", err, rollbackErr), http.StatusInternalServerError)
			return
		}
		http.Error(w, "could not delete wallpaper: "+err.Error(), http.StatusInternalServerError)
		return
	}

	s.E.ResetPlaylistTimer()
	s.E.Reload()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	b, ok := readID(w, r)
	if !ok {
		return
	}
	if err := s.E.Lib.Rename(b.ID, b.Name); err != nil {
		if _, exists := s.E.Lib.Get(b.ID); !exists {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/thumb/"), ".jpg")
	if _, ok := s.E.Lib.Get(id); !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(".jpg"))
	w.Header().Set("Cache-Control", "max-age=86400")
	http.ServeFile(w, r, s.E.Lib.ThumbPath(id))
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	b := s.E.Preview()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// previewStream sends each new frame as a multipart MJPEG part. Unlike polling
// /api/preview.jpg, this has no one-second delay between browser updates.
func (s *Server) previewStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")

	ticker := time.NewTicker(33 * time.Millisecond)
	defer ticker.Stop()
	var lastVersion int64
	for {
		if jpeg, version := s.E.PreviewFrame(); len(jpeg) > 0 && version > lastVersion {
			if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\nX-Frame-Version: %d\r\n\r\n", len(jpeg), version); err != nil {
				return
			}
			if _, err := w.Write(jpeg); err != nil {
				return
			}
			if _, err := io.WriteString(w, "\r\n"); err != nil {
				return
			}
			flusher.Flush()
			lastVersion = version
		}

		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) autostart(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Enabled bool `json:"enabled"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b) != nil || s.SetAutostart == nil {
		http.Error(w, "bad request", 400)
		return
	}
	if err := s.SetAutostart(b.Enabled); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
