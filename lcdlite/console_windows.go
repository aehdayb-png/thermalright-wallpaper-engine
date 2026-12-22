//go:build windows

package main

import (
	"os"
	"syscall"
)

func attachConsole() {
	_ = syscall.FreeConsole()
	_ = syscall.AllocConsole()
	os.Stdout = os.NewFile(uintptr(syscall.Stdout), "CONOUT$")
	os.Stderr = os.NewFile(uintptr(syscall.Stderr), "CONOUT$")
	os.Stdin = os.NewFile(uintptr(syscall.Stdin), "CONIN$")
}
