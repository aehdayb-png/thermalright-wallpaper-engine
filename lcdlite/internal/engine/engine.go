// Package engine runs the device connection, keeps the panel fed and rebuilds
// the picture whenever settings change.
package engine

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lcdlite/internal/config"
	"lcdlite/internal/img"
	"lcdlite/internal/proto"
	"lcdlite/internal/rgb"
	"lcdlite/internal/sysinfo"
	"lcdlite/internal/usb"
)

const Version = "0.9.11"

// Status is what the UI shows.
type Status struct {
	Connected  bool    `json:"connected"`
	Simulated  bool    `json:"simulated"`
	Device     string  `json:"device"`
	PM         int     `json:"pm"`
	SUB        int     `json:"sub"`
	W          int     `json:"w"`
	H          int     `json:"h"`
	ResKnown   bool    `json:"resKnown"`
	Source     string  `json:"source"`
	Building   string  `json:"building"`
	FPS               float64 `json:"fps"`
	PreviewFPS        float64 `json:"previewFps"`
	SendMs            float64 `json:"sendMs"`
	QueueReplacements int64   `json:"queueReplacements"`
	Frames            int64   `json:"frames"`
	MediaFrames       int64   `json:"mediaFrames"`
	Keepalives        int64   `json:"keepalives"`
	FrameBytes int     `json:"frameBytes"`
	FrameVer   int64   `json:"frameVer"`
	LastError  string  `json:"lastError"`
	BuildError string  `json:"buildError"`
	FFmpeg     bool    `json:"ffmpeg"`
	RotationEnabled bool `json:"rotationEnabled"`
	RotationActive bool `json:"rotationActive"`
	RotationCount int `json:"rotationCount"`
	RotationIntervalSec int `json:"rotationIntervalSec"`
	RotationRemainingSec int `json:"rotationRemainingSec"`
	Version    string  `json:"version"`
	RGBConnected bool `json:"rgbConnected"`
	RGBLastError string `json:"rgbLastError"`
	RGBColor string `json:"rgbColor"`
	RGBSampling bool `json:"rgbSampling"`
	RGBPalette bool `json:"rgbPalette"`
	RGBDevices []rgb.Device `json:"rgbDevices"`
	NativeRGBScanned bool `json:"nativeRGBScanned"`
	NativeRGBLastError string `json:"nativeRGBLastError"`
	NativeRGBDevices []rgb.NativeController `json:"nativeRGBDevices"`
	NativeRGBInfo *rgb.NativeHardwareInfo `json:"nativeRGBInfo,omitempty"`
	NativeRGBActive bool `json:"nativeRGBActive"`
	NativeRGBRecovered bool `json:"nativeRGBRecovered"`
	NativeRGBOutputError string `json:"nativeRGBOutputError"`
	NativeRGBLastUpdate string `json:"nativeRGBLastUpdate"`
}

type previewSnapshot struct {
	jpeg    []byte
	version int64
}

type sendSample struct {
	at time.Time
	d  time.Duration
}

type Engine struct {
	Cfg      *config.Store
	Lib      *Library
	CacheDir string
	Simulate bool
	SimDir   string
	// Opener overrides device opening (tests).
	Opener func() (proto.Transport, error)

	stats *sysinfo.Sampler

	mu      sync.Mutex
	nativeScanMu sync.Mutex // serialize all access to the native HID controller
	nativeOutputDone chan struct{}
	st      Status
	hsRaw   string
	ctx     context.Context
	cancel  context.CancelFunc
	srcMu   sync.RWMutex
	src     Source
	srcSig  string
	kick    chan struct{}
	wake    chan struct{}
	nativeW atomic.Int64
	nativeH atomic.Int64

	frameMu       sync.Mutex
	frame         atomic.Pointer[previewSnapshot]
	sentTimes     []time.Time
	previewTimes  []time.Time
	sendSamples   []sendSample
	queueReplacements atomic.Int64
	lastSwap          atomic.Int64 // Unix nanoseconds; accessed by scheduler and UI goroutines
	nightApplied      int
}

func New(cfg *config.Store, lib *Library, cacheDir string) *Engine {
	return &Engine{Cfg: cfg, Lib: lib, CacheDir: cacheDir, stats: sysinfo.New(),
		kick: make(chan struct{}, 1), wake: make(chan struct{}, 1)}
}

// Start launches the background loops; Stop cancels them.
func (e *Engine) Start() {
	e.ctx, e.cancel = context.WithCancel(context.Background())
	e.mu.Lock()
	e.st.Version = Version
	e.st.Simulated = e.Simulate
	// Native RGB discovery idles unless sync is enabled or an interrupted
	// session still needs its original controller settings restored.
	e.st.NativeRGBScanned = false
	e.st.NativeRGBLastError = "Controller has not been scanned. Use the read-only scan button."
	e.mu.Unlock()
	go e.deviceLoop()
	go e.builderLoop()
	go e.scheduleLoop()
	go e.rgbLoop()      // read-only discovery/recovery; gated by saved RGB settings
	go e.rgbColorLoop() // isolated sampler; never touches USB or HID
	e.nativeOutputDone = make(chan struct{})
	go func() {
		defer close(e.nativeOutputDone)
		e.rgbHardwareLoop()
	}()
	e.Reload()
}

func (e *Engine) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	if e.nativeOutputDone != nil {
		select {
		case <-e.nativeOutputDone:
		case <-time.After(2 * time.Second):
			Logf("native RGB output shutdown restore exceeded 2 seconds")
		}
	}
	e.stats.Stop()
	e.srcMu.Lock()
	if e.src != nil {
		e.src.Close()
		e.src = nil
	}
	e.srcMu.Unlock()
}

// Reload asks the builder to re-evaluate the configuration.
func (e *Engine) Reload() {
	select { case e.kick <- struct{}{}: default: }
}

func (e *Engine) wakeSender() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) Status() Status {
	if frame := e.frame.Load(); frame != nil {
		// The frame version is independent of the device-send counters.
		e.mu.Lock()
		e.st.FrameVer = frame.version
		e.mu.Unlock()
	}
	e.mu.Lock()
	st := e.st
	cut := time.Now().Add(-2 * time.Second)
	sent, preview, writes := 0, 0, 0
	var sendTotal time.Duration
	for _, t := range e.sentTimes {
		if t.After(cut) {
			sent++
		}
	}
	for _, t := range e.previewTimes {
		if t.After(cut) {
			preview++
		}
	}
	for _, sample := range e.sendSamples {
		if sample.at.After(cut) {
			writes++
			sendTotal += sample.d
		}
	}
	e.mu.Unlock()
	st.FPS = float64(sent) / 2
	st.PreviewFPS = float64(preview) / 2
	st.SendMs = 0
	if writes > 0 {
		st.SendMs = float64(sendTotal.Microseconds()) / 1000 / float64(writes)
	}
	st.QueueReplacements = e.queueReplacements.Load()
	st.FFmpeg = FindFFmpeg() != ""
	cfg := e.Cfg.Get()
	st.RGBDevices = append([]rgb.Device(nil), st.RGBDevices...)
	st.NativeRGBDevices = append([]rgb.NativeController(nil), st.NativeRGBDevices...)
	st.RotationEnabled = cfg.Playlist.Enabled
	st.RotationIntervalSec = cfg.Playlist.IntervalSec
	st.RotationCount = len(e.validPlaylistIDs(cfg.Playlist.IDs))
	st.RotationActive = st.RotationEnabled && st.RotationCount >= 2
	if st.RotationActive {
		last := e.lastSwap.Load()
		if last == 0 {
			st.RotationRemainingSec = st.RotationIntervalSec
		} else {
			remaining := time.Until(time.Unix(0, last).Add(time.Duration(st.RotationIntervalSec) * time.Second))
			if remaining > 0 {
				st.RotationRemainingSec = int((remaining + time.Second - 1) / time.Second)
			}
		}
	}
	if st.NativeRGBInfo != nil {
		info := *st.NativeRGBInfo
		st.NativeRGBInfo = &info
	}
	return st
}

// Preview returns the latest immutable JPEG snapshot.
func (e *Engine) Preview() []byte {
	jpeg, _ := e.PreviewFrame()
	return jpeg
}

// currentGIFPalette returns the cached whole-animation color profile when
// the active source is a GIF. It reads immutable metadata only; it never
// decodes or samples the currently playing frame.
func (e *Engine) currentGIFPalette() ([3]uint8, bool) {
	e.srcMu.RLock()
	defer e.srcMu.RUnlock()
	if source, ok := e.src.(interface {
		PaletteColor() ([3]uint8, bool)
	}); ok {
		return source.PaletteColor()
	}
	return [3]uint8{}, false
}

// PreviewFrame returns the latest JPEG and its monotonically increasing version.
// The returned bytes are immutable and remain valid after the next frame arrives.
func (e *Engine) PreviewFrame() ([]byte, int64) {
	if p := e.frame.Load(); p != nil {
		return p.jpeg, p.version
	}
	return nil, 0
}

func (e *Engine) setErr(s string) {
	e.mu.Lock()
	e.st.LastError = s
	e.mu.Unlock()
}

// ---- device ------------------------------------------------------------------

func (e *Engine) open() (proto.Transport, error) {
	if e.Opener != nil {
		return e.Opener()
	}
	if e.Simulate {
		if e.SimDir != "" {
			_ = os.MkdirAll(e.SimDir, 0o755)
		}
		return usb.NewSim(e.SimDir, 64, 1), nil
	}
	t, err := usb.Open(proto.VID, proto.PID)
	if errors.Is(err, usb.ErrNoDevice) {
		if list, lerr := usb.List(); lerr == nil && len(list) > 0 {
			var parts []string
			for _, c := range list {
				parts = append(parts, fmt.Sprintf("%04X:%04X (%s, driver %q)", c.VID, c.PID, c.Kind, c.Driver))
			}
			return nil, fmt.Errorf("found %s but not the supported 87AD:70DB bulk screen. Send me the Diagnostics text", strings.Join(parts, ", "))
		}
		return nil, errors.New("no Thermalright screen found on USB. Check the cooler's USB cable, and close the original TRCC program")
	}
	return t, err
}

func (e *Engine) deviceLoop() {
	backoff := time.Second
	for e.ctx.Err() == nil {
		tr, err := e.open()
		var info proto.Info
		if err == nil {
			for try := 0; try < 3; try++ {
				if info, err = proto.Handshake(tr); err == nil {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
			if err != nil {
				tr.Close()
			}
		}
		if err != nil {
			if msg := err.Error(); msg != e.Status().LastError {
				Logf("device: %v", err)
			}
			e.setErr(err.Error())
			e.setDisconnected()
			if !e.sleep(backoff) {
				return
			}
			if backoff < 5*time.Second {
				backoff += time.Second
			}
			continue
		}
		backoff = time.Second
		err = e.runSender(tr, info)
		tr.Close()
		e.setDisconnected()
		if err != nil && e.ctx.Err() == nil {
			Logf("device lost: %v", err)
			e.setErr(err.Error())
			if !e.sleep(1500 * time.Millisecond) {
				return
			}
		}
	}
}

func (e *Engine) sleep(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-e.ctx.Done():
		return false
	}
}

func (e *Engine) setDisconnected() {
	e.mu.Lock()
	e.st.Connected = false
	e.mu.Unlock()
}

// resolve picks the panel size for a handshake result.
func (e *Engine) resolve(info proto.Info) (w, h int, known bool) {
	cfg := e.Cfg.Get()
	if cfg.ForceRes {
		return cfg.ResW, cfg.ResH, true
	}
	return proto.Resolution(info.PM, cfg.ResW, cfg.ResH)
}

func (e *Engine) runSender(tr proto.Transport, info proto.Info) error {
	w, h, known := e.resolve(info)
	Logf("connected: %s %s -> %dx%d (table match: %v)", tr.Describe(), info, w, h, known)
	e.mu.Lock()
	e.st.Connected, e.st.Device, e.st.PM, e.st.SUB = true, tr.Describe(), int(info.PM), int(info.SUB)
	e.st.W, e.st.H, e.st.ResKnown, e.st.LastError = w, h, known, ""
	e.hsRaw = hex.EncodeToString(info.Raw)
	e.mu.Unlock()
	if int64(w) != e.nativeW.Load() || int64(h) != e.nativeH.Load() {
		e.nativeW.Store(int64(w))
		e.nativeH.Store(int64(h))
		e.Reload()
	}

	// Decode and publish frames independently from USB writes. The one-frame
	// queue deliberately replaces stale frames when the panel cannot keep up.
	frames := make(chan []byte, 1)
	producerCtx, cancelProducer := context.WithCancel(e.ctx)
	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		e.frameProducer(producerCtx, frames, w, h)
	}()
	defer func() {
		cancelProducer()
		<-producerDone
	}()

	var current []byte
	var keepaliveTimer *time.Timer
	var keepaliveC <-chan time.Time
	defer func() {
		if keepaliveTimer != nil {
			keepaliveTimer.Stop()
		}
	}()
	resetKeepalive := func() {
		d := time.Duration(e.Cfg.Get().KeepaliveMs) * time.Millisecond
		if d < 200*time.Millisecond {
			d = 200 * time.Millisecond
		}
		if keepaliveTimer == nil {
			keepaliveTimer = time.NewTimer(d)
		} else {
			if !keepaliveTimer.Stop() {
				select {
				case <-keepaliveTimer.C:
				default:
				}
			}
			keepaliveTimer.Reset(d)
		}
		keepaliveC = keepaliveTimer.C
	}
	send := func(jpg []byte, mediaFrame bool) error {
		started := time.Now()
		if err := proto.SendJPEG(tr, w, h, jpg); err != nil {
			return err
		}
		d := time.Since(started)
		now := time.Now()
		e.mu.Lock()
		e.st.Frames++
		e.st.FrameBytes = len(jpg)
		if mediaFrame {
			e.st.MediaFrames++
			e.sentTimes = append(e.sentTimes, now)
			if len(e.sentTimes) > 240 {
				e.sentTimes = e.sentTimes[len(e.sentTimes)-120:]
			}
		} else {
			e.st.Keepalives++
		}
		e.sendSamples = append(e.sendSamples, sendSample{at: now, d: d})
		if len(e.sendSamples) > 240 {
			e.sendSamples = e.sendSamples[len(e.sendSamples)-120:]
		}
		e.mu.Unlock()
		resetKeepalive()
		return nil
	}

	for {
		select {
		case <-e.ctx.Done():
			return nil
		case jpg := <-frames:
			if len(jpg) == 0 {
				continue
			}
			current = jpg
			if err := send(current, true); err != nil {
				return err
			}
		case <-keepaliveC:
			if len(current) == 0 {
				keepaliveC = nil
				continue
			}
			if err := send(current, false); err != nil {
				return err
			}
		}
	}
}

// frameProducer follows the source clock, not USB completion time. If it falls
// behind, it skips obsolete frames and publishes only the newest available one.
func (e *Engine) frameProducer(ctx context.Context, frames chan []byte, w, h int) {
	var active Source
	var current []byte
	var lastPreview []byte
	var nextFrameAt time.Time

	for ctx.Err() == nil {
		now := time.Now()
		e.srcMu.RLock()
		src := e.src
		if src != active {
			active = src
			current = nil
			nextFrameAt = time.Time{}
			lastPreview = e.Preview()
		}
		valid := src != nil
		if valid {
			sw, sh := src.Size()
			valid = sw == w && sh == h
		}
		if valid && (len(current) == 0 || nextFrameAt.IsZero() || !now.Before(nextFrameAt)) {
			due := nextFrameAt
			for catchups := 0; ; catchups++ {
				jpg, delay := src.Next(time.Now())
				wasEmpty := len(current) == 0
				if len(jpg) > 0 {
					current = jpg
					snapshot, changed := e.recordFrameIfChanged(&lastPreview, jpg)
					if changed || wasEmpty {
						if len(snapshot) == 0 {
							snapshot = e.recordFrame(jpg)
							lastPreview = snapshot
						}
						if offerLatestFrame(frames, snapshot) {
							e.queueReplacements.Add(1)
						}
					}
				}
				if delay <= 0 {
					delay = 100 * time.Millisecond
				}
				due = nextFrameDeadline(due, time.Now(), delay)
				now = time.Now()
				if due.After(now) {
					break
				}
				// Bound catch-up work after a long scheduler pause. The next
				// frame is now current; resume normal pacing from this instant.
				if catchups >= 7 {
					due = now.Add(delay)
					break
				}
			}
			nextFrameAt = due
		}
		e.srcMu.RUnlock()

		wait := 300 * time.Millisecond
		if valid && !nextFrameAt.IsZero() {
			wait = time.Until(nextFrameAt)
			if wait < 0 {
				wait = 0
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-e.wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

func nextFrameDeadline(previous, now time.Time, delay time.Duration) time.Time {
	if delay <= 0 {
		delay = 100 * time.Millisecond
	}
	if previous.IsZero() {
		return now.Add(delay)
	}
	return previous.Add(delay)
}

func offerLatestFrame(frames chan []byte, jpg []byte) bool {
	select {
	case frames <- jpg:
		return false
	default:
	}
	dropped := false
	select {
	case <-frames:
		dropped = true
	default:
	}
	select {
	case frames <- jpg:
	default:
	}
	return dropped
}

func (e *Engine) recordFrame(jpg []byte) []byte {
	cp := append([]byte(nil), jpg...)
	e.frameMu.Lock()
	version := int64(1)
	if previous := e.frame.Load(); previous != nil {
		version = previous.version + 1
	}
	e.frame.Store(&previewSnapshot{jpeg: cp, version: version})
	e.frameMu.Unlock()
	e.mu.Lock()
	now := time.Now()
	e.previewTimes = append(e.previewTimes, now)
	if len(e.previewTimes) > 240 {
		e.previewTimes = e.previewTimes[len(e.previewTimes)-120:]
	}
	e.mu.Unlock()
	return cp
}

func (e *Engine) recordFrameIfChanged(last *[]byte, jpg []byte) ([]byte, bool) {
	if len(jpg) == 0 {
		return nil, false
	}
	if bytes.Equal(*last, jpg) {
		return *last, false
	}
	cp := e.recordFrame(jpg)
	*last = cp
	return cp, true
}

// ---- building ----------------------------------------------------------------

func (e *Engine) effectiveBrightness(cfg config.Config, now time.Time) int {
	b := cfg.Brightness
	if cfg.Night.Enabled && inWindow(now, cfg.Night.Start, cfg.Night.End) {
		b = b * cfg.Night.Brightness / 100
	}
	return b
}

func inWindow(now time.Time, start, end string) bool {
	parse := func(s string) int {
		var h, m int
		fmt.Sscanf(s, "%d:%d", &h, &m)
		return h*60 + m
	}
	cur := now.Hour()*60 + now.Minute()
	s, en := parse(start), parse(end)
	if s == en {
		return false
	}
	if s < en {
		return cur >= s && cur < en
	}
	return cur >= s || cur < en
}

func (e *Engine) params(cfg config.Config) (Params, bool) {
	w, h := int(e.nativeW.Load()), int(e.nativeH.Load())
	if w == 0 || h == 0 {
		w, h = cfg.ResW, cfg.ResH
	}
	p := Params{
		W: w, H: h, Rot: cfg.Rotation,
		Fit:        img.Fit{Mode: cfg.FitMode, Zoom: cfg.Zoom, OffX: cfg.OffX, OffY: cfg.OffY, BG: cfg.FitBG},
		Brightness: e.effectiveBrightness(cfg, time.Now()),
		Widgets:    cfg.Widgets, CacheDir: e.CacheDir, FPS: cfg.VideoFPS, MaxSec: cfg.VideoMaxSec,
		Stats: e.stats.Get,
	}
	p.Black = cfg.ScreenOff
	if it, ok := e.Lib.Get(cfg.Active); ok && cfg.Active != "" {
		p.Item = &it
		p.Path = e.Lib.Path(it)
		if st, err := os.Stat(p.Path); err == nil {
			p.Mtime, p.FileSize = st.ModTime().UnixNano(), st.Size()
		}
		if it.Kind == "gif" || it.Kind == "video" {
			p.Widgets = nil // overlays are not baked into animated media (keeps CPU near zero)
		}
	}
	return p, true
}

func (e *Engine) builderLoop() {
	var cancel context.CancelFunc
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-e.kick:
		}
		// debounce slider drags
		for settled := false; !settled; {
			select {
			case <-e.kick:
			case <-time.After(200 * time.Millisecond):
				settled = true
			case <-e.ctx.Done():
				return
			}
		}
		cfg := e.Cfg.Get()
		p, _ := e.params(cfg)
		sig := p.Sig()
		e.srcMu.RLock()
		same := e.src != nil && sig == e.srcSig
		e.srcMu.RUnlock()
		if same {
			continue
		}
		needGPU := false
		hasWidgets := len(p.Widgets) > 0
		for _, w := range p.Widgets {
			if w.Kind == "gpu" || w.Kind == "gputemp" {
				needGPU = true
			}
		}
		if hasWidgets {
			e.stats.Start(needGPU)
		} else {
			e.stats.Stop()
		}
		if cancel != nil {
			cancel()
		}
		ctx, c := context.WithCancel(e.ctx)
		cancel = c
		go e.buildAndSwap(ctx, p, sig)
	}
}

func (e *Engine) buildAndSwap(ctx context.Context, p Params, sig string) {
	set := func(s string) {
		e.mu.Lock()
		e.st.Building = s
		e.mu.Unlock()
	}
	p.Progress = func(s string) {
		if ctx.Err() == nil {
			set(s)
		}
	}
	if p.Item != nil && (p.Item.Kind == "gif" || p.Item.Kind == "video") {
		set("Preparing " + p.Item.Name + "…")
	}
	t0 := time.Now()
	src, err := Build(ctx, p)
	if ctx.Err() != nil {
		if src != nil {
			src.Close()
		}
		return
	}
	set("")
	if err != nil {
		Logf("build failed: %v", err)
		e.mu.Lock()
		e.st.BuildError = err.Error()
		e.mu.Unlock()
		return
	}
	Logf("built %s source in %v", src.Kind(), time.Since(t0).Round(time.Millisecond))
	e.mu.Lock()
	e.st.BuildError, e.st.Source = "", src.Kind()
	e.mu.Unlock()
	// Seed the browser preview without consuming the first animation frame.
	if jpg := src.Preview(time.Now()); len(jpg) > 0 {
		e.recordFrame(jpg)
	}
	e.srcMu.Lock()
	old := e.src
	e.src, e.srcSig = src, sig
	e.srcMu.Unlock()
	if old != nil {
		old.Close()
	}
	if paletteSource, ok := src.(interface {
		PaletteColor() ([3]uint8, bool)
	}); ok {
		if palette, valid := paletteSource.PaletteColor(); valid {
			settings := e.Cfg.GetRGB()
			if settings.Enabled || settings.NativeEnabled {
				e.mu.Lock()
				e.st.RGBColor = rgb.ColorHex(palette)
				e.st.RGBSampling = false
				e.st.RGBPalette = true
				e.st.RGBLastError = ""
				e.mu.Unlock()
			}
		}
	}
	e.wakeSender()
}

// scheduleLoop handles the playlist and night dimming.
func (e *Engine) scheduleLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	e.lastSwap.Store(time.Now().UnixNano())
	for {
		select {
		case <-e.ctx.Done():
			return
		case <-t.C:
		}
		cfg := e.Cfg.Get()
		if b := e.effectiveBrightness(cfg, time.Now()); b != e.nightApplied {
			e.nightApplied = b
			e.Reload()
		}
		pl := cfg.Playlist
		ids := e.validPlaylistIDs(pl.IDs)
		if pl.Enabled && len(ids) >= 2 && time.Since(time.Unix(0, e.lastSwap.Load())) >= time.Duration(pl.IntervalSec)*time.Second {
			next := ids[0]
			if pl.Shuffle {
				choices := ids
				for len(choices) > 1 && choices[0] == cfg.Active {
					choices = choices[1:]
				}
				next = choices[rand.Intn(len(choices))]
				if next == cfg.Active {
					next = ids[(indexOf(ids, cfg.Active)+1)%len(ids)]
				}
			} else {
				for i, id := range ids {
					if id == cfg.Active {
						next = ids[(i+1)%len(ids)]
						break
					}
				}
			}
			e.lastSwap.Store(time.Now().UnixNano())
			if next != cfg.Active {
				if err := e.Cfg.Update(func(c *config.Config) { c.Active = next }); err != nil {
					Logf("playlist rotation could not persist next wallpaper %q: %v", next, err)
				} else {
					e.Reload()
				}
			}
		}
	}
}

func indexOf(ids []string, id string) int {
	for i, candidate := range ids {
		if candidate == id {
			return i
		}
	}
	return -1
}

// ResetPlaylistTimer restarts the interval after a manual change.
func (e *Engine) ResetPlaylistTimer() { e.lastSwap.Store(time.Now().UnixNano()) }

// validPlaylistIDs removes deleted and duplicate IDs so rotation cannot stall
// on stale library entries.
func (e *Engine) validPlaylistIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	valid := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		if _, ok := e.Lib.Get(id); !ok {
			continue
		}
		seen[id] = struct{}{}
		valid = append(valid, id)
	}
	return valid
}

// ---- diagnostics ----------------------------------------------------------------

func (e *Engine) Diagnostics() string {
	var b strings.Builder
	st := e.Status()
	cfg := e.Cfg.Get()
	fmt.Fprintf(&b, "LCD Lite %s on %s/%s, Go %s\n", Version, runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "connected=%v simulated=%v device=%q\nPM=%d SUB=%d panel=%dx%d tableMatch=%v\n", st.Connected, st.Simulated, st.Device, st.PM, st.SUB, st.W, st.H, st.ResKnown)
	e.mu.Lock()
	fmt.Fprintf(&b, "handshake[0:64]=%s\n", e.hsRaw)
	e.mu.Unlock()
	fmt.Fprintf(&b, "source=%s frames=%d lastFrameBytes=%d lastError=%q buildError=%q ffmpeg=%v\n", st.Source, st.Frames, st.FrameBytes, st.LastError, st.BuildError, st.FFmpeg)
	fmt.Fprintf(&b, "performance: mediaFPS=%.1f previewFPS=%.1f avgUSBWriteMs=%.2f queueReplacements=%d mediaFrames=%d usbWrites=%d keepalives=%d\n", st.FPS, st.PreviewFPS, st.SendMs, st.QueueReplacements, st.MediaFrames, st.Frames, st.Keepalives)
	fmt.Fprintf(&b, "rotation: enabled=%v active=%v selected=%d interval=%ds remaining=%ds\n", st.RotationEnabled, st.RotationActive, st.RotationCount, st.RotationIntervalSec, st.RotationRemainingSec)
	fmt.Fprintf(&b, "settings: fit=%s zoom=%.2f rot=%d bright=%d keepaliveMs=%d res=%dx%d force=%v\n", cfg.FitMode, cfg.Zoom, cfg.Rotation, cfg.Brightness, cfg.KeepaliveMs, cfg.ResW, cfg.ResH, cfg.ForceRes)
	if !e.Simulate {
		list, err := usb.List()
		if err != nil {
			fmt.Fprintf(&b, "usb list error: %v\n", err)
		}
		if len(list) == 0 {
			b.WriteString("USB: no known Thermalright LCD ids present\n")
		}
		for _, c := range list {
			fmt.Fprintf(&b, "USB: %04X:%04X %s driver=%q path=%v instance=%s\n", c.VID, c.PID, c.Kind, c.Driver, c.Path != "", c.InstanceID)
		}
	}
	b.WriteString("--- log ---\n")
	b.WriteString(RecentLog(40))
	b.WriteString("\n")
	return b.String()
}
