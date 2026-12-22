package usb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Sim is a software LCD: it answers the handshake, reassembles frames,
// validates headers and writes the last JPEG to disk. Used for tests and --simulate.
type Sim struct {
	mu       sync.Mutex
	dir      string
	pm, sub  byte
	pending  []byte
	want     int
	Frames   atomic.Int64
	FailAt   int64 // if >0, Write fails once Frames reaches it (simulates unplug)
	LastW    int
	LastH    int
	LastSize int
	closed   bool
}

func NewSim(dir string, pm, sub byte) *Sim { return &Sim{dir: dir, pm: pm, sub: sub} }

func (s *Sim) Describe() string { return fmt.Sprintf("SIMULATED 87AD:70DB PM=%d", s.pm) }

func (s *Sim) Write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("sim: closed")
	}
	if s.FailAt > 0 && s.Frames.Load() >= s.FailAt {
		return errors.New("sim: device unplugged")
	}
	if len(p) == 64 && s.want == 0 && p[0] == 0x12 && p[1] == 0x34 && p[2] == 0x56 && p[3] == 0x78 && p[56] == 1 {
		return nil // handshake request
	}
	s.pending = append(s.pending, p...)
	if s.want == 0 && len(s.pending) >= 64 {
		h := s.pending
		if h[0] != 0x12 || h[1] != 0x34 || h[2] != 0x56 || h[3] != 0x78 || binary.LittleEndian.Uint32(h[4:]) != 2 || binary.LittleEndian.Uint32(h[56:]) != 2 {
			s.pending = nil
			return errors.New("sim: bad frame header")
		}
		s.LastW = int(binary.LittleEndian.Uint32(h[8:]))
		s.LastH = int(binary.LittleEndian.Uint32(h[12:]))
		s.want = 64 + int(binary.LittleEndian.Uint32(h[60:]))
	}
	if s.want > 0 && len(s.pending) >= s.want {
		payload := s.pending[64:s.want]
		s.LastSize = len(payload)
		if s.dir != "" {
			_ = os.WriteFile(filepath.Join(s.dir, "last.jpg"), payload, 0o644)
		}
		s.Frames.Add(1)
		s.pending, s.want = nil, 0
	}
	return nil
}

// LastFrameInfo returns the last complete frame dimensions and payload size safely.
func (s *Sim) LastFrameInfo() (w, h, size int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LastW, s.LastH, s.LastSize
}

func (s *Sim) WriteZLP() error { return nil }

func (s *Sim) Read(p []byte) (int, error) {
	b := make([]byte, 1024)
	b[24], b[36] = s.pm, s.sub
	return copy(p, b), nil
}

func (s *Sim) Close() error { s.mu.Lock(); s.closed = true; s.mu.Unlock(); return nil }
