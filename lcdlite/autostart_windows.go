//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"

	"lcdlite/internal/procutil"
)

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func autostartEnabled() bool {
	return procutil.Hide(exec.Command("reg", "query", runKey, "/v", "LCDLite")).Run() == nil
}

func setAutostart(on bool) error {
	if !on {
		_ = procutil.Hide(exec.Command("reg", "delete", runKey, "/v", "LCDLite", "/f")).Run()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	out, err := procutil.Hide(exec.Command("reg", "add", runKey, "/v", "LCDLite", "/t", "REG_SZ",
		"/d", fmt.Sprintf(`"%s" --minimized`, exe), "/f")).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg add failed: %s", out)
	}
	return nil
}

var _ = fmt.Sprint
