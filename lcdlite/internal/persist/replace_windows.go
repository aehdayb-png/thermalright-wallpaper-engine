//go:build windows

package persist

import (
	"fmt"
	"syscall"
	"unsafe"
)

var moveFileExW = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

const (
	moveFileReplaceExisting = 0x1
	moveFileWriteThrough    = 0x8
)

func replaceFile(tempPath, destinationPath string) error {
	from, err := syscall.UTF16PtrFromString(tempPath)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destinationPath)
	if err != nil {
		return err
	}
	r, _, callErr := moveFileExW.Call(
		uintptr(unsafe.Pointer(from)),
		uintptr(unsafe.Pointer(to)),
		moveFileReplaceExisting|moveFileWriteThrough,
	)
	if r == 0 {
		if callErr == syscall.Errno(0) {
			callErr = syscall.GetLastError()
		}
		return fmt.Errorf("MoveFileExW: %w", callErr)
	}
	return nil
}
