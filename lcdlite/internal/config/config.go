// Package config persists settings as JSON under the user's config dir.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"lcdlite/internal/persist"
)

type Widget struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`   // clock, date, cpu, ram, gpu, gputemp, text
	Text   string  `json:"text"`   // text widget content / label override
	Format string  `json:"format"` // Go time layout for clock/date
	X      float64 `json:"x"`      // anchor position 0..1
	Y      float64 `json:"y"`
	Align  string  `json:"align"` // left, center, right
	Size   float64 `json:"size"`  // percent of canvas height
	Color  string  `json:"color"`
	Shadow bool    `json:"shadow"`
}

type Playlist struct {
	Enabled     bool     `json:"enabled"`
	IDs         []string `json:"ids"`
	IntervalSec int      `json:"intervalSec"`
	Shuffle     bool     `json:"shuffle"`
}

type Night struct {
	Enabled    bool   `json:"enabled"`
	Start      string `json:"start"` // HH:MM
	End        string `json:"end"`
	Brightness int    `json:"brightness"`
}

type NativeRGBHeader struct {
	ID       string `json:"id"`
	Enabled  bool   `json:"enabled"`
	LEDCount int    `json:"ledCount"`
}

type RGBSync struct {
	Enabled       bool             `json:"enabled"`
	Address       string           `json:"address"`
	Selected      []string         `json:"selected"`
	UpdateMs      int              `json:"updateMs"`
	NativeEnabled bool             `json:"nativeEnabled"`
	NativeHeaders []NativeRGBHeader `json:"nativeHeaders"`
	NativeRestorePending bool `json:"nativeRestorePending"`
	NativeOriginalCountCodes [6]uint8 `json:"nativeOriginalCountCodes"`
}

type Config struct {
	Token       string   `json:"token"`
	Port        int      `json:"port"`
	Active      string   `json:"active"`
	FitMode     string   `json:"fitMode"` // fill, fit, stretch
	Zoom        float64  `json:"zoom"`
	OffX        float64  `json:"offX"`
	OffY        float64  `json:"offY"`
	FitBG       string   `json:"fitBg"` // blur or #RRGGBB
	Brightness  int      `json:"brightness"`
	Rotation    int      `json:"rotation"`
	ScreenOff   bool     `json:"screenOff"`
	Widgets     []Widget `json:"widgets"`
	Playlist    Playlist `json:"playlist"`
	Night       Night    `json:"night"`
	KeepaliveMs int      `json:"keepaliveMs"`
	ResW        int      `json:"resW"` // fallback size when the PM byte is unknown
	ResH        int      `json:"resH"`
	ForceRes    bool     `json:"forceRes"` // always use ResW x ResH
	VideoFPS    int      `json:"videoFps"`
	VideoMaxSec int      `json:"videoMaxSec"`
	OpenUI      bool     `json:"openUi"` // open the control page on start
	RGB         RGBSync  `json:"rgb"`
}

func Default() Config {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return Config{
		Token: hex.EncodeToString(b), Port: 8765, FitMode: "fill", Zoom: 1, FitBG: "blur",
		Brightness: 100, KeepaliveMs: 1000, ResW: 2400, ResH: 1080, VideoFPS: 24, VideoMaxSec: 60,
		Night:    Night{Start: "23:00", End: "07:00", Brightness: 25},
		Playlist: Playlist{IDs: []string{}, IntervalSec: 300},
		OpenUI:   true,
		RGB: RGBSync{
			Address: "127.0.0.1:6742", Selected: []string{}, UpdateMs: 1200,
			NativeHeaders: []NativeRGBHeader{
				{ID: "argb1", LEDCount: 0},
				{ID: "argb2", LEDCount: 0},
				{ID: "argb3", LEDCount: 0},
			},
		},
		Widgets: []Widget{
			{ID: "clock", Kind: "clock", Format: "15:04", X: 0.5, Y: 0.40, Align: "center", Size: 22, Color: "#FFFFFF", Shadow: true},
			{ID: "date", Kind: "date", Format: "Monday, 2 January", X: 0.5, Y: 0.68, Align: "center", Size: 7, Color: "#DDDDDD", Shadow: true},
		},
	}
}

// Store is a mutex-guarded config with atomic JSON persistence.
type Store struct {
	mu   sync.RWMutex
	path string
	c    Config
}

func Dir() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "LCDLite")
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "config.json"), c: Default()}
	b, err := os.ReadFile(s.path)
	if err == nil {
		var saved Config
		if decodeErr := json.Unmarshal(b, &saved); decodeErr != nil {
			backup, backupErr := backupCorrupt(s.path)
			if backupErr != nil {
				return nil, fmt.Errorf("config is corrupt (%v) and could not be backed up: %w", decodeErr, backupErr)
			}
			log.Printf("config is corrupt; moved it to %s and loaded defaults: %v", backup, decodeErr)
		} else {
			s.c = merge(Default(), saved)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return s, s.save()
}

// backupCorrupt preserves an unreadable settings file before defaults are written.
func backupCorrupt(path string) (string, error) {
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

// merge fills zero values of c with defaults d for fields that must not be zero.
func merge(d, c Config) Config {
	if c.Token == "" {
		c.Token = d.Token
	}
	if c.Port == 0 {
		c.Port = d.Port
	}
	if c.FitMode == "" {
		c.FitMode = d.FitMode
	}
	if c.Zoom < 1 {
		c.Zoom = 1
	}
	if c.FitBG == "" {
		c.FitBG = d.FitBG
	}
	if c.KeepaliveMs < 200 {
		c.KeepaliveMs = d.KeepaliveMs
	}
	if c.ResW == 0 || c.ResH == 0 {
		c.ResW, c.ResH = d.ResW, d.ResH
	}
	if c.VideoFPS == 0 {
		c.VideoFPS = d.VideoFPS
	}
	if c.VideoMaxSec == 0 {
		c.VideoMaxSec = d.VideoMaxSec
	}
	if c.Playlist.IntervalSec < 5 {
		c.Playlist.IntervalSec = d.Playlist.IntervalSec
	}
	// Older settings files may not contain the widgets field. Restore defaults
	// only when it is absent; an explicit empty slice still means "no widgets".
	if c.Widgets == nil {
		c.Widgets = append([]Widget(nil), d.Widgets...)
	}
	if c.RGB.Address == "" { c.RGB.Address = d.RGB.Address }
	if c.RGB.UpdateMs < 500 { c.RGB.UpdateMs = d.RGB.UpdateMs }
	if c.RGB.UpdateMs > 5000 { c.RGB.UpdateMs = 5000 }
	if c.RGB.Selected == nil { c.RGB.Selected = []string{} }
	if c.RGB.NativeHeaders == nil {
		c.RGB.NativeHeaders = append([]NativeRGBHeader(nil), d.RGB.NativeHeaders...)
	}
	seenNativeHeaders := make(map[string]bool, len(c.RGB.NativeHeaders))
	validNativeHeaders := c.RGB.NativeHeaders[:0]
	for _, header := range c.RGB.NativeHeaders {
		switch header.ID {
		case "argb1", "argb2", "argb3":
		default:
			continue
		}
		if seenNativeHeaders[header.ID] { continue }
		seenNativeHeaders[header.ID] = true
		if header.LEDCount < 0 { header.LEDCount = 0 }
		if header.LEDCount > 256 { header.LEDCount = 256 }
		validNativeHeaders = append(validNativeHeaders, header)
	}
	c.RGB.NativeHeaders = validNativeHeaders
	if c.Playlist.IDs == nil {
		c.Playlist.IDs = []string{}
	}
	if c.Night.Start == "" {
		c.Night.Start, c.Night.End, c.Night.Brightness = d.Night.Start, d.Night.End, d.Night.Brightness
	}
	if c.Brightness < 0 || c.Brightness > 100 {
		c.Brightness = 100
	}
	return c
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.c)
}

// GetRGB returns only RGB settings so the optional worker avoids copying
// unrelated widget and playlist configuration on each low-rate poll.
func (s *Store) GetRGB() RGBSync {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rgb := s.c.RGB
	rgb.Selected = append([]string{}, s.c.RGB.Selected...)
	rgb.NativeHeaders = append([]NativeRGBHeader(nil), s.c.RGB.NativeHeaders...)
	return rgb
}

// Update applies fn to an isolated copy and only publishes it in memory after
// the atomic disk write succeeds. Failed persistence must not leave the running
// process using settings that will disappear on restart.
func (s *Store) Update(fn func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	next := cloneConfig(s.c)
	fn(&next)
	next = merge(Default(), next)
	if err := writeConfig(s.path, next); err != nil {
		return err
	}
	s.c = next
	return nil
}

func cloneConfig(c Config) Config {
	// Preserve nil versus explicitly empty slices. An empty Widgets slice
	// intentionally means "show no widgets" and must not become nil (defaults).
	if c.Widgets != nil {
		c.Widgets = append([]Widget{}, c.Widgets...)
	}
	if c.Playlist.IDs != nil {
		c.Playlist.IDs = append([]string{}, c.Playlist.IDs...)
	}
	if c.RGB.Selected != nil {
		c.RGB.Selected = append([]string{}, c.RGB.Selected...)
	}
	if c.RGB.NativeHeaders != nil {
		c.RGB.NativeHeaders = append([]NativeRGBHeader{}, c.RGB.NativeHeaders...)
	}
	return c
}

func (s *Store) save() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	return writeConfig(s.path, s.c)
}

func writeConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return persist.Write(path, b, 0o600)
}
