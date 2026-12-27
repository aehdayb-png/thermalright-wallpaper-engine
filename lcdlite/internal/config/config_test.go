package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestConcurrentUpdatesPersistValidJSON(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		value := i % 101
		go func() {
			defer wg.Done()
			errs <- store.Update(func(c *Config) {
				c.Brightness = value
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("Update: %v", err)
		}
	}

	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved Config
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("config file is not valid JSON: %v", err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen config: %v", err)
	}
	if got := reopened.Get().Brightness; got < 0 || got > 100 {
		t.Fatalf("persisted brightness out of range: %d", got)
	}
}

func TestDefaultPlaylistIDsIsInitialized(t *testing.T) {
	if ids := Default().Playlist.IDs; ids == nil || len(ids) != 0 {
		t.Fatalf("default playlist IDs = %#v, want an empty non-nil slice", ids)
	}
}

func TestOpenInitializesPlaylistIDs(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"playlist":{"enabled":false,"intervalSec":300}}`)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ids := store.Get().Playlist.IDs; ids == nil || len(ids) != 0 {
		t.Fatalf("playlist IDs = %#v, want an empty non-nil slice", ids)
	}
}

func TestOpenPreservesCorruptConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	broken := []byte(`{"brightness":`)
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get().Brightness; got != 100 {
		t.Fatalf("default brightness = %d, want 100", got)
	}
	if got, err := os.ReadFile(path + ".bad"); err != nil {
		t.Fatalf("corrupt backup missing: %v", err)
	} else if string(got) != string(broken) {
		t.Fatalf("backup changed: %q", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fresh config was not written: %v", err)
	}
}

func TestOpenKeepsMultipleCorruptConfigBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	for _, name := range []string{path + ".bad", path} {
		if err := os.WriteFile(name, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bad.1"); err != nil {
		t.Fatalf("second corrupt backup missing: %v", err)
	}
}

func TestRGBSyncDefaultsToDisabledAndConservativeRate(t *testing.T) {
	c:=Default()
	if c.RGB.Enabled { t.Fatal("RGB sync must be opt-in") }
	if c.RGB.UpdateMs!=1200 { t.Fatalf("RGB update interval=%d, want 1200ms",c.RGB.UpdateMs) }
	if c.RGB.Selected==nil || len(c.RGB.Selected)!=0 { t.Fatalf("selected devices=%#v, want empty initialized slice",c.RGB.Selected) }
}

func TestLegacyConfigReceivesRGBDefaults(t *testing.T) {
	dir:=t.TempDir()
	if err:=os.WriteFile(filepath.Join(dir,"config.json"),[]byte(`{"brightness":80}`),0o600);err!=nil{t.Fatal(err)}
	store,err:=Open(dir);if err!=nil{t.Fatal(err)}
	got:=store.Get().RGB
	if got.Enabled || got.UpdateMs!=1200 || got.Address!="127.0.0.1:6742" {
		t.Fatalf("unexpected RGB defaults: %+v",got)
	}
}

func TestGetCopiesRGBDeviceSelection(t *testing.T) {
	store,err:=Open(t.TempDir());if err!=nil{t.Fatal(err)}
	if err:=store.Update(func(c *Config){c.RGB.Selected=[]string{"board"}});err!=nil{t.Fatal(err)}
	got:=store.Get()
	got.RGB.Selected[0]="changed"
	if store.Get().RGB.Selected[0]!="board"{t.Fatal("Get returned the mutable RGB selection slice")}
}

func TestGetRGBCopiesOnlyItsSelection(t *testing.T) {
	store,err:=Open(t.TempDir());if err!=nil{t.Fatal(err)}
	if err:=store.Update(func(c *Config){c.RGB.Selected=[]string{"ram"}});err!=nil{t.Fatal(err)}
	got:=store.GetRGB()
	got.Selected[0]="changed"
	if store.GetRGB().Selected[0]!="ram"{t.Fatal("GetRGB returned mutable selection storage")}
}


func TestNativeRGBDefaultsAreDisabledAndUnselected(t *testing.T) {
	cfg := Default()
	if cfg.RGB.NativeEnabled {
		t.Fatal("native hardware output must default to disabled")
	}
	if len(cfg.RGB.NativeHeaders) != 3 {
		t.Fatalf("native header defaults=%d, want 3", len(cfg.RGB.NativeHeaders))
	}
	for _, h := range cfg.RGB.NativeHeaders {
		if h.Enabled || h.LEDCount != 0 {
			t.Fatalf("native header must default off with unknown LED count: %+v", h)
		}
	}
}

func TestNativeRGBLegacyConfigReceivesSafeHeaderDefaults(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(c *Config) {
		c.RGB = RGBSync{Enabled: true}
	}); err != nil {
		t.Fatal(err)
	}
	got := store.GetRGB()
	if got.NativeEnabled {
		t.Fatal("native output was enabled by legacy config merge")
	}
	if len(got.NativeHeaders) != 3 {
		t.Fatalf("native header defaults=%d, want 3", len(got.NativeHeaders))
	}
}

func TestGetRGBCopiesNativeHeaderSettings(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(c *Config) {
		c.RGB.NativeHeaders[0].LEDCount = 12
	}); err != nil {
		t.Fatal(err)
	}
	got := store.GetRGB()
	got.NativeHeaders[0].LEDCount = 99
	if store.GetRGB().NativeHeaders[0].LEDCount != 12 {
		t.Fatal("GetRGB returned the mutable native header slice")
	}
}

func TestMergeSanitizesNativeHeaderSettings(t *testing.T) {
	cfg := merge(Default(), Config{RGB: RGBSync{
		NativeHeaders: []NativeRGBHeader{
			{ID: "argb1", Enabled: true, LEDCount: 500},
			{ID: "bad-header", Enabled: true, LEDCount: 12},
			{ID: "argb1", Enabled: true, LEDCount: 24},
			{ID: "argb2", Enabled: true, LEDCount: -2},
		},
	}})
	if len(cfg.RGB.NativeHeaders) != 2 {
		t.Fatalf("sanitized headers=%+v", cfg.RGB.NativeHeaders)
	}
	if cfg.RGB.NativeHeaders[0].LEDCount != 256 || cfg.RGB.NativeHeaders[1].LEDCount != 0 {
		t.Fatalf("counts were not clamped: %+v", cfg.RGB.NativeHeaders)
	}
}


func TestNativeRGBRestoreBaselinePersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := [6]uint8{4, 3, 2, 1, 0, 4}
	if err := store.Update(func(c *Config) {
		c.RGB.NativeRestorePending = true
		c.RGB.NativeOriginalCountCodes = want
	}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.GetRGB()
	if !got.NativeRestorePending || got.NativeOriginalCountCodes != want {
		t.Fatalf("restore baseline did not survive restart: pending=%v codes=%v", got.NativeRestorePending, got.NativeOriginalCountCodes)
	}
	if err := reopened.Update(func(c *Config) {
		c.RGB.NativeRestorePending = false
	}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.GetRGB().NativeRestorePending {
		t.Fatal("restore-pending marker was not cleared")
	}
}


func TestUpdateDoesNotPublishWhenPersistenceFails(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(c *Config) {
		c.Playlist.IDs = []string{"existing"}
		c.RGB.Selected = []string{"board"}
	}); err != nil {
		t.Fatal(err)
	}
	before := store.Get()
	originalPath := store.path
	store.path = filepath.Join(t.TempDir(), "missing-parent", "config.json")

	err = store.Update(func(c *Config) {
		c.Brightness = 23
		c.Widgets[0].Text = "must not leak into memory"
		c.Playlist.IDs = append(c.Playlist.IDs, "new")
		c.RGB.Selected[0] = "changed"
	})
	store.path = originalPath

	if err == nil {
		t.Fatal("expected persistence failure")
	}
	if after := store.Get(); !reflect.DeepEqual(after, before) {
		t.Fatalf("failed update changed in-memory config: before=%+v after=%+v", before, after)
	}
}


func TestUpdatePreservesExplicitEmptyWidgets(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(c *Config) {
		c.Widgets = []Widget{}
	}); err != nil {
		t.Fatal(err)
	}
	got := store.Get().Widgets
	if got == nil || len(got) != 0 {
		t.Fatalf("explicitly empty widgets were replaced: %#v", got)
	}
}
