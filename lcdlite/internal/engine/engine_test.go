package engine

import (
	"context"
	"bytes"
	"errors"
	"strings"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lcdlite/internal/config"
	"lcdlite/internal/proto"
	"lcdlite/internal/usb"
)

func gradientPNG(w, h int) []byte {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}

func testGIF() []byte {
	var g gif.GIF
	pal := color.Palette{color.Black, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}}
	for i := 0; i < 4; i++ {
		fr := image.NewPaletted(image.Rect(0, 0, 160, 90), pal)
		for y := 0; y < 90; y++ {
			for x := 0; x < 160; x++ {
				fr.SetColorIndex(x, y, uint8(1+(i+x/40)%3))
			}
		}
		g.Image = append(g.Image, fr)
		g.Delay = append(g.Delay, 5)
	}
	var b bytes.Buffer
	gif.EncodeAll(&b, &g)
	return b.Bytes()
}

type env struct {
	e   *Engine
	lib *Library
	cfg *config.Store
	dir string
}

func newEnv(t *testing.T, opener func() (proto.Transport, error)) *env {
	dir := t.TempDir()
	cfg, err := config.Open(filepath.Join(dir, "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Update(func(c *config.Config) { c.KeepaliveMs = 200 })
	lib, err := OpenLibrary(filepath.Join(dir, "lib"))
	if err != nil {
		t.Fatal(err)
	}
	e := New(cfg, lib, filepath.Join(dir, "cache"))
	e.Opener = opener
	e.Start()
	t.Cleanup(e.Stop)
	return &env{e, lib, cfg, dir}
}

func waitFor(t *testing.T, d time.Duration, what string, f func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s\n%s", what, RecentLog(15))
}

func TestStaticImageOverlayKeepaliveAndReconnect(t *testing.T) {
	out := t.TempDir()
	var mu sync.Mutex
	var sims []*usb.Sim
	opener := func() (proto.Transport, error) {
		mu.Lock()
		defer mu.Unlock()
		s := usb.NewSim(out, 99, 1) // PM 99 is unknown -> falls back to 2400x1080
		if len(sims) == 0 {
			s.FailAt = 4 // first connection dies after 4 frames
		}
		sims = append(sims, s)
		return s, nil
	}
	v := newEnv(t, opener)
	it, err := v.lib.Add("grad.png", bytes.NewReader(gradientPNG(3000, 2000)))
	if err != nil {
		t.Fatal(err)
	}
	v.cfg.Update(func(c *config.Config) { c.Active = it.ID })
	v.e.Reload()

	waitFor(t, 10*time.Second, "first frames", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(sims) > 0 && sims[0].Frames.Load() >= 3
	})
	// the unplug at frame 4 must trigger a reconnect with a fresh handshake
	waitFor(t, 15*time.Second, "reconnect", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(sims) > 1 && sims[1].Frames.Load() >= 3
	})
	st := v.e.Status()
	if !st.Connected || st.W != 2400 || st.H != 1080 || st.ResKnown {
		t.Fatalf("status %+v", st)
	}
	mu.Lock()
	s := sims[1]
	mu.Unlock()
	lastW, lastH, lastSize := s.LastFrameInfo()
	if lastW != 2400 || lastH != 1080 || lastSize > proto.MaxPayload {
		t.Fatalf("frame %dx%d size %d", lastW, lastH, lastSize)
	}
	b, _ := os.ReadFile(filepath.Join(out, "last.jpg"))
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || im.Bounds().Dx() != 2400 || im.Bounds().Dy() != 1080 {
		t.Fatalf("decode: %v %v", err, im)
	}
	os.WriteFile("/tmp/test_overlay.jpg", b, 0o644)
	// keepalive: frames keep flowing for a static picture
	n0 := s.Frames.Load()
	time.Sleep(900 * time.Millisecond)
	if s.Frames.Load() < n0+3 {
		t.Fatalf("keepalive too slow: %d -> %d", n0, s.Frames.Load())
	}
}

func TestRotationBrightnessGIF(t *testing.T) {
	out := t.TempDir()
	sim := usb.NewSim(out, 99, 1)
	var once sync.Once
	v := newEnv(t, func() (proto.Transport, error) {
		var tr proto.Transport = sim
		first := false
		once.Do(func() { first = true })
		if !first {
			return nil, os.ErrNotExist
		}
		return tr, nil
	})
	it, err := v.lib.Add("anim.gif", bytes.NewReader(testGIF()))
	if err != nil {
		t.Fatal(err)
	}
	v.cfg.Update(func(c *config.Config) {
		c.Active, c.Rotation, c.Brightness, c.FitMode = it.ID, 90, 50, "fill"
	})
	v.e.Reload()
	waitFor(t, 15*time.Second, "gif frames", func() bool { return sim.Frames.Load() >= 6 })
	if v.e.Status().Source != "gif" {
		t.Fatalf("source %q", v.e.Status().Source)
	}
	// native size stays 2400x1080 even though the logical canvas is rotated
	lastW, lastH, _ := sim.LastFrameInfo()
	if lastW != 2400 || lastH != 1080 {
		t.Fatalf("native size %dx%d", lastW, lastH)
	}
	// second start must reuse the on-disk cache
	ents, _ := os.ReadDir(v.e.CacheDir)
	if len(ents) < 2 {
		t.Fatalf("cache files: %v", ents)
	}
}

func TestPlaylistRotationAdvancesAndReportsCountdown(t *testing.T) {
	out := t.TempDir()
	sim := usb.NewSim(out, 99, 1)
	v := newEnv(t, func() (proto.Transport, error) { return sim, nil })
	waitFor(t, time.Second, "playlist scheduler startup", func() bool { return v.e.lastSwap.Load() != 0 })
	first, err := v.lib.Add("first.png", bytes.NewReader(gradientPNG(80, 45)))
	if err != nil { t.Fatal(err) }
	second, err := v.lib.Add("second.png", bytes.NewReader(gradientPNG(80, 45)))
	if err != nil { t.Fatal(err) }
	if err := v.cfg.Update(func(c *config.Config) {
		c.Active = first.ID
		c.Playlist.Enabled = true
		c.Playlist.IntervalSec = 5
		c.Playlist.IDs = []string{first.ID, second.ID}
	}); err != nil { t.Fatal(err) }
	v.e.ResetPlaylistTimer()
	v.e.lastSwap.Store(time.Now().Add(-6 * time.Second).UnixNano())
	waitFor(t, 3*time.Second, "automatic playlist advance", func() bool {
		return v.cfg.Get().Active == second.ID
	})
	st := v.e.Status()
	if !st.RotationEnabled || !st.RotationActive || st.RotationCount != 2 {
		t.Fatalf("rotation status does not report active playlist: %+v", st)
	}
	if st.RotationIntervalSec != 5 || st.RotationRemainingSec > 5 {
		t.Fatalf("unexpected rotation countdown: %+v", st)
	}
}

func TestNightWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	if !inWindow(at(23, 30), "23:00", "07:00") || !inWindow(at(3, 0), "23:00", "07:00") || inWindow(at(12, 0), "23:00", "07:00") {
		t.Fatal("overnight window")
	}
	if !inWindow(at(13, 0), "12:00", "14:00") || inWindow(at(15, 0), "12:00", "14:00") {
		t.Fatal("same-day window")
	}
}

func TestPreviewFrameSnapshotDetectsReusedBuffers(t *testing.T) {
	e := New(nil, nil, t.TempDir())
	buffer := []byte{0xff, 0xd8, 0x11, 0xd9}
	var last []byte

	e.recordFrameIfChanged(&last, buffer)
	first, firstVersion := e.PreviewFrame()
	if firstVersion != 1 || !bytes.Equal(first, []byte{0xff, 0xd8, 0x11, 0xd9}) {
		t.Fatalf("unexpected first preview frame: version=%d bytes=%v", firstVersion, first)
	}

	// Simulate a decoder reusing the same backing array for the next frame.
	buffer[2] = 0x22
	e.recordFrameIfChanged(&last, buffer)
	second, secondVersion := e.PreviewFrame()
	if secondVersion != 2 || !bytes.Equal(second, []byte{0xff, 0xd8, 0x22, 0xd9}) {
		t.Fatalf("reused buffer was not captured: version=%d bytes=%v", secondVersion, second)
	}
	if first[2] != 0x11 {
		t.Fatalf("older preview snapshot was mutated: %v", first)
	}

	// Repeated keep-alive frames should not generate redundant preview updates.
	e.recordFrameIfChanged(&last, buffer)
	_, thirdVersion := e.PreviewFrame()
	if thirdVersion != secondVersion {
		t.Fatalf("identical frame advanced version: %d -> %d", secondVersion, thirdVersion)
	}
}

func TestPreviewFrameVersionsStayMonotonic(t *testing.T) {
	e := New(nil, nil, t.TempDir())
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(value byte) {
			defer wg.Done()
			e.recordFrame([]byte{value})
		}(byte(i))
	}
	wg.Wait()
	_, version := e.PreviewFrame()
	if version != workers {
		t.Fatalf("got preview version %d, want %d", version, workers)
	}
}

func TestLibraryRenameAndDeletePersist(t *testing.T) {
	dir := t.TempDir()
	lib, err := OpenLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	item, err := lib.Add("sample.png", bytes.NewReader(gradientPNG(80, 45)))
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Rename(item.ID, "Renamed sample"); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	items := reopened.List()
	if len(items) != 1 || items[0].Name != "Renamed sample" {
		t.Fatalf("rename was not persisted: %+v", items)
	}
	if err := reopened.Delete(item.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err = OpenLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(reopened.List()); got != 0 {
		t.Fatalf("delete was not persisted, library still has %d item(s)", got)
	}
}

func TestGIFFrameDurationPreservesShortDelays(t *testing.T) {
	cases := []struct {
		delay int
		want  time.Duration
	}{
		{delay: 0, want: 100 * time.Millisecond},
		{delay: 1, want: 10 * time.Millisecond},
		{delay: 2, want: 20 * time.Millisecond},
		{delay: 5, want: 50 * time.Millisecond},
		{delay: 10, want: 100 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := gifFrameDuration(tc.delay); got != tc.want {
			t.Errorf("gifFrameDuration(%d) = %v, want %v", tc.delay, got, tc.want)
		}
	}
}

func TestVideoOutputRejectsPartialFFmpegFailure(t *testing.T) {
	err := validateVideoOutput(24, "decoder failed", errors.New("exit status 1"))
	if err == nil || !strings.Contains(err.Error(), "24 frames") || !strings.Contains(err.Error(), "decoder failed") {
		t.Fatalf("expected partial-output failure, got %v", err)
	}
	if err := validateVideoOutput(0, "", nil); err == nil {
		t.Fatal("expected an error when FFmpeg produced no frames")
	}
	if err := validateVideoOutput(24, "", nil); err != nil {
		t.Fatalf("valid output rejected: %v", err)
	}
}

func TestPlaylistTimerConcurrentReset(t *testing.T) {
	e := &Engine{}
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				e.ResetPlaylistTimer()
			}
		}()
	}
	wg.Wait()
	if e.lastSwap.Load() == 0 {
		t.Fatal("playlist timer was not set")
	}
}

func TestOfferLatestFrameReplacesStaleQueueEntry(t *testing.T) {
	frames := make(chan []byte, 1)
	if dropped := offerLatestFrame(frames, []byte("old")); dropped {
		t.Fatal("first frame should not be dropped")
	}
	if dropped := offerLatestFrame(frames, []byte("new")); !dropped {
		t.Fatal("replacing a queued stale frame should be counted")
	}
	got := <-frames
	if string(got) != "new" {
		t.Fatalf("queue retained %q, want newest frame", got)
	}
}

func TestFrameDeadlineDoesNotAccumulateSendTime(t *testing.T) {
	start := time.Unix(100, 0)
	firstDue := nextFrameDeadline(time.Time{}, start, 40*time.Millisecond)
	// Pretend USB blocked for 60 ms. The next frame remains anchored to the
	// previous media deadline instead of adding another 40 ms after the write.
	nextDue := nextFrameDeadline(firstDue, start.Add(60*time.Millisecond), 40*time.Millisecond)
	want := start.Add(80 * time.Millisecond)
	if !nextDue.Equal(want) {
		t.Fatalf("next deadline %v, want %v", nextDue, want)
	}
	if !nextDue.After(start.Add(60 * time.Millisecond)) {
		t.Fatal("next frame should be due 20 ms after the simulated USB write")
	}
}

func TestOpenLibraryPreservesCorruptMetadata(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.json")
	broken := []byte(`[{"id":`)
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}

	lib, err := OpenLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if items := lib.List(); len(items) != 0 {
		t.Fatalf("recovered library has %d items, want empty", len(items))
	}
	if got, err := os.ReadFile(path + ".bad"); err != nil {
		t.Fatalf("corrupt backup missing: %v", err)
	} else if string(got) != string(broken) {
		t.Fatalf("backup changed: %q", got)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "[]" {
		t.Fatalf("fresh empty library = %q, err %v", got, err)
	}
}

func TestFindFFmpegRetriesAfterItIsInstalled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("LOCALAPPDATA", "")
	ffMu.Lock()
	ffPath = ""
	ffMu.Unlock()
	t.Cleanup(func() {
		ffMu.Lock()
		ffPath = ""
		ffMu.Unlock()
	})
	if got := FindFFmpeg(); got != "" {
		t.Fatalf("unexpected FFmpeg before install: %q", got)
	}
	name := "ffmpeg"
	if os.PathSeparator == '\\' {
		name = "ffmpeg.exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("test executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindFFmpeg(); got != path {
		t.Fatalf("FindFFmpeg after install = %q, want %q", got, path)
	}
}

func TestGIFBuildCachesWholeAnimationPalette(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "palette.gif")
	if err := os.WriteFile(path, testGIF(), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	item := &Item{ID: "palette-test", Name: "palette.gif", Kind: "gif"}
	params := Params{
		W: 160, H: 90, Brightness: 100,
		Item: item, Path: path, Mtime: info.ModTime().UnixNano(),
		FileSize: info.Size(), CacheDir: filepath.Join(dir, "cache"),
	}

	first, err := buildGIF(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	firstProfile, ok := first.(interface{ PaletteColor() ([3]uint8, bool) })
	if !ok {
		first.Close()
		t.Fatal("GIF source does not expose its cached palette")
	}
	firstColor, ok := firstProfile.PaletteColor()
	if !ok {
		first.Close()
		t.Fatal("GIF build did not compute a palette color")
	}
	first.Close()

	// Reopening the cached sequence must reuse exactly the same palette
	// without decoding the GIF or re-sampling its playing frames.
	cached, err := buildGIF(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	defer cached.Close()
	cachedProfile, ok := cached.(interface{ PaletteColor() ([3]uint8, bool) })
	if !ok {
		t.Fatal("cached GIF source does not expose its palette")
	}
	cachedColor, ok := cachedProfile.PaletteColor()
	if !ok || cachedColor != firstColor {
		t.Fatalf("cached GIF palette=%v valid=%v, want %v", cachedColor, ok, firstColor)
	}
}

func TestGIFPaletteFrameWeightsAreBoundedAndTimeWeighted(t *testing.T) {
	weights := gifPaletteFrameWeights(nil, 120, 8)
	samples, selectedFrames := 0, 0
	for _, weight := range weights {
		samples += weight
		if weight > 0 {
			selectedFrames++
		}
	}
	if samples != 8 || selectedFrames > 8 {
		t.Fatalf("sample weights total=%d across %d frames; want 8 total samples and at most 8 frames", samples, selectedFrames)
	}

	all := gifPaletteFrameWeights([]int{1, 1, 1, 1}, 4, 8)
	for i, weight := range all {
		if weight != 1 {
			t.Fatalf("short GIF frame %d has sample weight %d, want 1", i, weight)
		}
	}

	// Most of this animation's running time belongs to frame 4, so evenly
	// spaced time samples should give that frame most of the palette weight.
	longFrame := gifPaletteFrameWeights([]int{1, 1, 1, 100, 1, 1}, 6, 6)
	if longFrame[3] <= 1 {
		t.Fatalf("long-lived frame received too little palette weight: %v", longFrame)
	}
}

func TestEngineReadsPaletteFromActiveGIFSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "active.gif")
	if err := os.WriteFile(path, testGIF(), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	item := &Item{ID: "active-palette", Name: "active.gif", Kind: "gif"}
	source, err := buildGIF(context.Background(), Params{
		W: 160, H: 90, Brightness: 100, Item: item, Path: path,
		Mtime: info.ModTime().UnixNano(), FileSize: info.Size(),
		CacheDir: filepath.Join(dir, "cache"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()

	e := New(nil, nil, dir)
	e.src = source
	color, ok := e.currentGIFPalette()
	if !ok {
		t.Fatal("active GIF palette was not exposed to the engine")
	}
	if color == ([3]uint8{}) {
		t.Fatal("unexpected zero palette color")
	}
}
