package ui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"lcdlite/internal/config"
	"lcdlite/internal/engine"
)

func testServer(t *testing.T) (*Server, *config.Store, *engine.Library) {
	s, cfg, lib, _ := testServerWithDir(t)
	return s, cfg, lib
}

func testServerWithDir(t *testing.T) (*Server, *config.Store, *engine.Library, string) {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Open(dir + "/config")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := engine.OpenLibrary(dir + "/library")
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(cfg, lib, dir+"/cache")
	return &Server{E: e, Port: 8765}, cfg, lib, dir
}

func blockConfigWrites(t *testing.T, root string) {
	t.Helper()
	configDir := filepath.Join(root, "config")
	if err := os.RemoveAll(configDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configDir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func pngUpload(t *testing.T, lib *engine.Library, name string) engine.Item {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	im.Set(0, 0, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	it, err := lib.Add(name+".png", &b)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func serveAuthed(s *Server, method, path string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, bytes.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "lt", Value: s.E.Cfg.Get().Token})
	if method == http.MethodPost {
		r.Header.Set("X-Requested-With", "lcdlite")
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestNativeRGBScanRequiresAuthAndPOST(t *testing.T) {
	s, _, _ := testServer(t)

	unauth := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/rgb/scan", nil)
	unauth.Header.Set("X-Requested-With", "lcdlite")
	unauthW := httptest.NewRecorder()
	s.Handler().ServeHTTP(unauthW, unauth)
	if unauthW.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated scan status = %d, want %d", unauthW.Code, http.StatusUnauthorized)
	}

	getW := serveAuthed(s, http.MethodGet, "/api/rgb/scan", nil)
	if getW.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET scan status = %d, want %d", getW.Code, http.StatusMethodNotAllowed)
	}
}

func TestSetConfigDoesNotRestoreStaleActiveWallpaper(t *testing.T) {
	s, cfg, lib := testServer(t)
	active := pngUpload(t, lib, "active")
	if err := cfg.Update(func(c *config.Config) { c.Active = active.ID }); err != nil {
		t.Fatal(err)
	}
	incoming := cfg.Get()
	incoming.Active = "" // stale browser snapshot
	incoming.Brightness = 42
	body, _ := json.Marshal(incoming)
	w := serveAuthed(s, http.MethodPost, "/api/config", body)
	if w.Code != http.StatusOK {
		t.Fatalf("config response %d: %s", w.Code, w.Body)
	}
	got := cfg.Get()
	if got.Active != active.ID || got.Brightness != 42 {
		t.Fatalf("config after save: active=%q brightness=%d", got.Active, got.Brightness)
	}
}

func TestDeleteActiveWallpaperSelectsNextPlaylistItem(t *testing.T) {
	s, cfg, lib := testServer(t)
	first := pngUpload(t, lib, "first")
	second := pngUpload(t, lib, "second")
	if err := cfg.Update(func(c *config.Config) {
		c.Active = first.ID
		c.Playlist.IDs = []string{first.ID, second.ID}
	}); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"id": first.ID})
	w := serveAuthed(s, http.MethodPost, "/api/delete", body)
	if w.Code != http.StatusOK {
		t.Fatalf("delete response %d: %s", w.Code, w.Body)
	}
	if got := cfg.Get().Active; got != second.ID {
		t.Fatalf("active after delete = %q, want %q", got, second.ID)
	}
}

func TestSetConfigTruncatesWidgetTextOnRuneBoundary(t *testing.T) {
	s, cfg, _ := testServer(t)
	incoming := cfg.Get()
	incoming.Widgets = []config.Widget{{ID: "unicode", Kind: "text", Text: string(bytes.Repeat([]byte("a"), 199)) + "😀" + "b"}}
	body, _ := json.Marshal(incoming)
	w := serveAuthed(s, http.MethodPost, "/api/config", body)
	if w.Code != http.StatusOK {
		t.Fatalf("config response %d: %s", w.Code, w.Body)
	}
	got := cfg.Get().Widgets[0].Text
	if !utf8.ValidString(got) || len([]rune(got)) != 200 {
		t.Fatalf("widget text invalid or wrong length: valid=%v runes=%d", utf8.ValidString(got), len([]rune(got)))
	}
}


func TestSetConfigPreservesEngineOwnedNativeRestoreMetadata(t *testing.T) {
	s, cfg, _ := testServer(t)
	original := [6]uint8{4, 3, 2, 1, 0, 4}
	if err := cfg.Update(func(c *config.Config) {
		c.RGB.NativeRestorePending = true
		c.RGB.NativeOriginalCountCodes = original
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate a browser that loaded its config before the engine saved the
	// recovery marker, then submits an otherwise valid settings change.
	incoming := cfg.Get()
	incoming.RGB.NativeRestorePending = false
	incoming.RGB.NativeOriginalCountCodes = [6]uint8{0, 0, 0, 0, 0, 0}
	incoming.Brightness = 37
	body, err := json.Marshal(incoming)
	if err != nil {
		t.Fatal(err)
	}
	w := serveAuthed(s, http.MethodPost, "/api/config", body)
	if w.Code != http.StatusOK {
		t.Fatalf("config response %d: %s", w.Code, w.Body)
	}
	got := cfg.Get().RGB
	if !got.NativeRestorePending || got.NativeOriginalCountCodes != original {
		t.Fatalf("stale browser save changed recovery metadata: pending=%v codes=%v", got.NativeRestorePending, got.NativeOriginalCountCodes)
	}
	if cfg.Get().Brightness != 37 {
		t.Fatal("ordinary settings update was not applied")
	}
}


func TestActiveReturnsErrorWhenConfigPersistenceFails(t *testing.T) {
	s, cfg, lib, dir := testServerWithDir(t)
	item := pngUpload(t, lib, "active")
	blockConfigWrites(t, dir)

	body, _ := json.Marshal(map[string]string{"id": item.ID})
	w := serveAuthed(s, http.MethodPost, "/api/active", body)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("active response status=%d body=%s", w.Code, w.Body)
	}
	if got := cfg.Get().Active; got != "" {
		t.Fatalf("failed active save changed in-memory active ID to %q", got)
	}
}

func TestDeleteDoesNotRemoveWallpaperWhenConfigCannotBeSaved(t *testing.T) {
	s, cfg, lib, dir := testServerWithDir(t)
	first := pngUpload(t, lib, "first")
	second := pngUpload(t, lib, "second")
	if err := cfg.Update(func(c *config.Config) {
		c.Active = first.ID
		c.Playlist.IDs = []string{first.ID, second.ID}
	}); err != nil {
		t.Fatal(err)
	}
	blockConfigWrites(t, dir)

	body, _ := json.Marshal(map[string]string{"id": first.ID})
	w := serveAuthed(s, http.MethodPost, "/api/delete", body)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("delete response status=%d body=%s", w.Code, w.Body)
	}
	if _, found := lib.Get(first.ID); !found {
		t.Fatal("wallpaper was deleted even though configuration could not be saved")
	}
	if got := cfg.Get().Active; got != first.ID {
		t.Fatalf("failed delete changed active ID to %q", got)
	}
}

func TestUploadReportsFailureToPersistAutoSelectedWallpaper(t *testing.T) {
	s, cfg, lib, dir := testServerWithDir(t)
	blockConfigWrites(t, dir)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("files", "new.png")
	if err != nil {
		t.Fatal(err)
	}
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	im.Set(0, 0, color.White)
	if err := png.Encode(part, im); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765/api/upload", &body)
	r.AddCookie(&http.Cookie{Name: "lt", Value: cfg.Get().Token})
	r.Header.Set("X-Requested-With", "lcdlite")
	r.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("upload response status=%d body=%s", w.Code, w.Body)
	}
	var result struct {
		Added  []engine.Item
		Errors []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Added) != 1 {
		t.Fatalf("uploaded items=%d, want 1; response=%s", len(result.Added), w.Body)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "could not save it as the active wallpaper") {
		t.Fatalf("upload did not report failed auto-selection: %+v", result.Errors)
	}
	if cfg.Get().Active != "" {
		t.Fatal("failed auto-selection changed in-memory active wallpaper")
	}
	if _, found := lib.Get(result.Added[0].ID); !found {
		t.Fatal("successfully uploaded wallpaper disappeared after active selection save failed")
	}
}


func TestDeleteRestoresConfigWhenLibraryMetadataCannotBeSaved(t *testing.T) {
	s, cfg, lib, dir := testServerWithDir(t)
	first := pngUpload(t, lib, "first")
	second := pngUpload(t, lib, "second")
	if err := cfg.Update(func(c *config.Config) {
		c.Active = first.ID
		c.Playlist.IDs = []string{first.ID, second.ID}
	}); err != nil {
		t.Fatal(err)
	}

	metadata := filepath.Join(dir, "library", "library.json")
	if err := os.Remove(metadata); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(metadata, 0o700); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]string{"id": first.ID})
	w := serveAuthed(s, http.MethodPost, "/api/delete", body)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("delete response status=%d body=%s", w.Code, w.Body)
	}
	if _, found := lib.Get(first.ID); !found {
		t.Fatal("library item was removed despite failed library metadata save")
	}
	got := cfg.Get()
	if got.Active != first.ID || len(got.Playlist.IDs) != 2 ||
		got.Playlist.IDs[0] != first.ID || got.Playlist.IDs[1] != second.ID {
		t.Fatalf("configuration was not rolled back after delete failure: active=%q playlist=%v", got.Active, got.Playlist.IDs)
	}
}
