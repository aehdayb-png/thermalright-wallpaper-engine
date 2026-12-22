// Package persist provides small, durable file replacement helpers.
package persist

import (
	"fmt"
	"os"
	"path/filepath"
)

// Write writes data to a temporary file beside path, flushes it, then replaces
// path. Keeping the temporary file on the same volume makes the final rename
// atomic on platforms that support atomic replacement.
func Write(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmp := f.Name()
	defer func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}()

	if err := f.Chmod(mode); err != nil {
		return fmt.Errorf("set temporary file permissions: %w", err)
	}
	n, err := f.Write(data)
	if err != nil {
		return fmt.Errorf("write temporary file: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("write temporary file: short write %d/%d", n, len(data))
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("flush temporary file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	return replaceFile(tmp, path)
}
