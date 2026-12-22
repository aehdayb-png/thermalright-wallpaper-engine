//go:build !windows

package tray

import "errors"

func Run(open, quit func()) error { return errors.New("tray is only available on Windows") }
func Stop()                       {}
