//go:build windows

// Package procutil runs helper programs without flashing console windows.
package procutil

import (
	"os/exec"
	"syscall"
)

func Hide(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c
}
