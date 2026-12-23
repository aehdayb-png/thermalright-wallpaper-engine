// LCD Lite: a tiny, fast replacement for the Thermalright TRCC wallpaper software
// for coolers with the 87AD:70DB bulk LCD (e.g. Wonder Vision 360).
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"lcdlite/internal/config"
	"lcdlite/internal/engine"
	"lcdlite/internal/tray"
	"lcdlite/internal/ui"
)

var crashDiagnosticFile *os.File

// configureCrashDiagnostics captures panics from every goroutine. A recover in
// main cannot see panics raised by engine or tray worker goroutines.
func configureCrashDiagnostics() {
	path := filepath.Join(os.TempDir(), "LCDLite-startup-diagnostic.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = f.Close()
		return
	}
	crashDiagnosticFile = f
}

func main() {
	configureCrashDiagnostics()
	defer func() {
		if recovered := recover(); recovered != nil {
			msg := fmt.Sprintf("LCD Lite startup panic: %v\n%s", recovered, debug.Stack())
			writeStartupDiagnostic(msg)
			attachConsole()
			fmt.Fprintln(os.Stderr, msg)
			os.Exit(2)
		}
	}()
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("lcdlite", flag.ContinueOnError)
	minimized := fs.Bool("minimized", false, "start in the tray without opening the control page")
	simulate := fs.Bool("simulate", false, "use a software screen instead of USB (for testing)")
	simDir := fs.String("simdir", "", "with --simulate: folder where the last frame is saved as last.jpg")
	port := fs.Int("port", 0, "control page port (default: saved setting, 8765)")
	dataDir := fs.String("data", "", "settings folder (default: %APPDATA%\\LCDLite)")
	secs := fs.Int("secs", 8, "test: seconds to show the test card")
	size := fs.String("size", "", "test: force a panel size such as 2400x1080")
	if err := fs.Parse(args); err != nil {
		msg := fmt.Sprintf("LCD Lite argument parse error: %v\nargs=%q", err, os.Args[1:])
		writeStartupDiagnostic(msg)
		attachConsole()
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(2)
	}
	switch cmd {
	case "version", "--version":
		fmt.Println("LCD Lite", engine.Version)
		return
	case "probe":
		attachConsole()
		out := runProbe(*simulate)
		fmt.Print(out)
		dir := *dataDir
		if dir == "" {
			dir = config.Dir()
		}
		_ = os.MkdirAll(dir, 0o755)
		p := filepath.Join(dir, "probe.txt")
		if os.WriteFile(p, []byte(out), 0o644) == nil {
			fmt.Println("\n(also saved to", p+")")
		}
		return
	case "test":
		attachConsole()
		var w, h int
		if *size != "" {
			fmt.Sscanf(*size, "%dx%d", &w, &h)
		}
		fmt.Println(runTest(*simulate, *secs, w, h))
		return
	case "", "run":
	default:
		msg := fmt.Sprintf("LCD Lite unknown command %q; args=%q", cmd, os.Args[1:])
		writeStartupDiagnostic(msg)
		attachConsole()
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(2)
	}
	run(*minimized, *simulate, *simDir, *port, *dataDir)
}

func writeStartupDiagnostic(msg string) {
	path := filepath.Join(os.TempDir(), "LCDLite-startup-diagnostic.log")
	_ = os.WriteFile(path, []byte(time.Now().Format(time.RFC3339)+"\n"+msg+"\n"), 0o600)
}

func fatal(msg string) {
	engine.Logf("fatal: %s", msg)
	attachConsole()
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func pageURL(port int, token string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", port, token)
}

// isOurs reports whether an LCD Lite control page already answers on the port.
func isOurs(port int) bool {
	c := http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return strings.Contains(string(b), "LCD Lite")
}

func run(minimized, simulate bool, simDir string, portFlag int, dataDir string) {
	if dataDir == "" {
		dataDir = config.Dir()
	}
	cfg, err := config.Open(dataDir)
	if err != nil {
		fatal("cannot open settings: " + err.Error())
	}
	engine.InitLog(dataDir)
	c := cfg.Get()
	port := c.Port
	if portFlag != 0 {
		port = portFlag
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if isOurs(port) { // already running: just show its page
			openBrowser(pageURL(port, c.Token))
			return
		}
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			fatal("cannot open a local port: " + err.Error())
		}
		port = ln.Addr().(*net.TCPAddr).Port
		_ = cfg.Update(func(cc *config.Config) { cc.Port = port })
	}

	lib, err := engine.OpenLibrary(filepath.Join(dataDir, "library"))
	if err != nil {
		fatal("cannot open library: " + err.Error())
	}
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		cacheRoot = dataDir
	}
	cacheDir := filepath.Join(cacheRoot, "LCDLite", "cache")
	engine.PruneCache(cacheDir, 1500<<20)

	e := engine.New(cfg, lib, cacheDir)
	e.Simulate, e.SimDir = simulate, simDir
	e.Start()

	done := make(chan struct{})
	var once sync.Once
	var srv *http.Server
	quit := func() {
		once.Do(func() {
			engine.Logf("quitting")
			e.Stop()
			tray.Stop()
			if srv != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = srv.Shutdown(ctx)
				cancel()
			}
			close(done)
		})
	}
	s := &ui.Server{E: e, Port: port, Quit: quit, Autostart: autostartEnabled, SetAutostart: setAutostart}
	srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			engine.Logf("http: %v", err)
		}
	}()
	engine.Logf("LCD Lite %s started, control page on port %d", engine.Version, port)

	open := func() { openBrowser(pageURL(port, cfg.Get().Token)) }
	go func() {
		if err := tray.Run(open, quit); err != nil {
			engine.Logf("tray unavailable: %v", err)
		}
	}()
	first := len(lib.List()) == 0
	if (!minimized && c.OpenUI) || first && !minimized {
		time.AfterFunc(400*time.Millisecond, open)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sig:
		quit()
	case <-done:
	}
}
