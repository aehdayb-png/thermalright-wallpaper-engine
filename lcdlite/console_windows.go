//go:build windows

package main

import (
	"os"
	"syscall"
)

func attachConsole() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	_, _, _ = kernel32.NewProc("FreeConsole").Call()
	_, _, _ = kernel32.NewProc("AllocConsole").Call()
	os.Stdout = os.NewFile(uintptr(syscall.Stdout), "CONOUT$")
	os.Stderr = os.NewFile(uintptr(syscall.Stderr), "CONOUT$")
	os.Stdin = os.NewFile(uintptr(syscall.Stdin), "CONIN$")
}
