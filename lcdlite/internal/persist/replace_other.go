//go:build !windows

package persist

import "os"

func replaceFile(tempPath, destinationPath string) error {
	return os.Rename(tempPath, destinationPath)
}
