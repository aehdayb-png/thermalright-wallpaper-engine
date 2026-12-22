package config

import (
	"encoding/json"
	"os"
	"path/filepath"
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
