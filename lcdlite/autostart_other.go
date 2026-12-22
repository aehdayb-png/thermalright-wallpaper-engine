//go:build !windows

package main

func autostartEnabled() bool { return false }
func setAutostart(bool) error { return nil }
