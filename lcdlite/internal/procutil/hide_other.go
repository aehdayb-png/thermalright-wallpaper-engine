//go:build !windows

package procutil

import "os/exec"

func Hide(c *exec.Cmd) *exec.Cmd { return c }
