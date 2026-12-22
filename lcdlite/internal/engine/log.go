package engine

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ring keeps the last log lines in memory for the diagnostics page.
type ring struct {
	mu    sync.Mutex
	lines []string
	file  io.Writer
}

var logRing = &ring{}

// InitLog opens lcdlite.log (truncated when over 1 MB) next to the config.
func InitLog(dir string) {
	p := filepath.Join(dir, "lcdlite.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		_ = os.Rename(p, p+".old")
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		logRing.file = f
	}
}

func Logf(format string, a ...any) {
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, a...)
	logRing.mu.Lock()
	logRing.lines = append(logRing.lines, line)
	if len(logRing.lines) > 200 {
		logRing.lines = logRing.lines[len(logRing.lines)-200:]
	}
	if logRing.file != nil {
		fmt.Fprintln(logRing.file, line)
	}
	logRing.mu.Unlock()
	fmt.Fprintln(os.Stderr, line)
}

func RecentLog(n int) string {
	logRing.mu.Lock()
	defer logRing.mu.Unlock()
	l := logRing.lines
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}
