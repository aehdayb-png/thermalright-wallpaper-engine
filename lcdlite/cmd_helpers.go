package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"lcdlite/internal/engine"
	"lcdlite/internal/procutil"
	"lcdlite/internal/proto"
	"lcdlite/internal/usb"
)

// openBrowser opens url, preferring an Edge/Chrome "app window" on Windows.
func openBrowser(url string) {
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base == "" {
				continue
			}
			for _, rel := range []string{`\Microsoft\Edge\Application\msedge.exe`, `\Google\Chrome\Application\chrome.exe`} {
				if _, err := os.Stat(base + rel); err == nil {
					if procutil.Hide(exec.Command(base+rel, "--app="+url, "--window-size=1180,820")).Start() == nil {
						return
					}
				}
			}
		}
		_ = procutil.Hide(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
		return
	}
	_ = exec.Command("xdg-open", url).Start()
}

func openDevice(simulate bool, simDir string) (proto.Transport, error) {
	if simulate {
		return usb.NewSim(simDir, 99, 1), nil
	}
	return usb.Open(proto.VID, proto.PID)
}

// runProbe prints everything useful for support and tries a real handshake.
func runProbe(simulate bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "LCD Lite %s probe\n", engine.Version)
	if !simulate {
		list, err := usb.List()
		if err != nil {
			fmt.Fprintf(&b, "USB enumeration error: %v\n", err)
		}
		if len(list) == 0 {
			b.WriteString("No known Thermalright LCD USB ids found (87AD:70DB, 0416:5302/5406/5408/5409, 0402:3922).\n")
		}
		for _, c := range list {
			fmt.Fprintf(&b, "found %04X:%04X  %s\n   driver=%q  winusb-path=%v\n   instance=%s\n", c.VID, c.PID, c.Kind, c.Driver, c.Path != "", c.InstanceID)
		}
	}
	tr, err := openDevice(simulate, "")
	if err != nil {
		fmt.Fprintf(&b, "open: %v\n", err)
		return b.String()
	}
	defer tr.Close()
	fmt.Fprintf(&b, "opened: %s\n", tr.Describe())
	info, err := proto.Handshake(tr)
	if err != nil {
		fmt.Fprintf(&b, "handshake: %v\n", err)
		return b.String()
	}
	w, h, known := proto.Resolution(info.PM, 2400, 1080)
	fmt.Fprintf(&b, "handshake OK: %s\nreply[0:64] = % x\npanel size: %dx%d (matched in PM table: %v)\n", info, info.Raw, w, h, known)
	return b.String()
}

// runTest shows colour bars on the panel for the given seconds.
func runTest(simulate bool, secs int, forceW, forceH int) string {
	tr, err := openDevice(simulate, "")
	if err != nil {
		return "open: " + err.Error()
	}
	defer tr.Close()
	info, err := proto.Handshake(tr)
	if err != nil {
		return "handshake: " + err.Error()
	}
	w, h, known := proto.Resolution(info.PM, 2400, 1080)
	if forceW > 0 {
		w, h = forceW, forceH
	}
	jpg, err := engine.TestFrame(w, h)
	if err != nil {
		return "encode: " + err.Error()
	}
	fmt.Printf("sending %dx%d test card (%d bytes, PM %d table match %v) for %d s ...\n", w, h, len(jpg), info.PM, known, secs)
	end := time.Now().Add(time.Duration(secs) * time.Second)
	n := 0
	for time.Now().Before(end) {
		if err := proto.SendJPEG(tr, w, h, jpg); err != nil {
			return fmt.Sprintf("send failed after %d frames: %v", n, err)
		}
		n++
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Sprintf("done, %d frames sent", n)
}
