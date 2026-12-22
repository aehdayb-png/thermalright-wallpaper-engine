// Package sysinfo samples CPU / RAM / GPU load cheaply (1 Hz, only while an overlay needs it).
package sysinfo

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"lcdlite/internal/procutil"
)

// Stats values are percentages (temperature in °C); negative means "not available".
type Stats struct{ CPU, RAM, GPU, GPUTemp float64 }

type Sampler struct {
	mu      sync.Mutex
	cur     Stats
	stop    chan struct{}
	running bool
	gpu     bool
}

func New() *Sampler { return &Sampler{cur: Stats{-1, -1, -1, -1}} }

// Start begins sampling (idempotent). needGPU enables nvidia-smi polling.
func (s *Sampler) Start(needGPU bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gpu = needGPU
	if s.running {
		return
	}
	s.running = true
	s.stop = make(chan struct{})
	go s.loop(s.stop)
}

func (s *Sampler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		close(s.stop)
		s.running = false
	}
}

func (s *Sampler) Get() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

func (s *Sampler) loop(stop chan struct{}) {
	prev := cpuTimes()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		now := cpuTimes()
		st := Stats{CPU: -1, RAM: ramPercent(), GPU: -1, GPUTemp: -1}
		if dt := now.total - prev.total; dt > 0 {
			st.CPU = 100 * float64(dt-(now.idle-prev.idle)) / float64(dt)
		}
		prev = now
		s.mu.Lock()
		wantGPU := s.gpu
		old := s.cur
		s.mu.Unlock()
		st.GPU, st.GPUTemp = old.GPU, old.GPUTemp
		if wantGPU && n%2 == 0 { // every 2 s
			st.GPU, st.GPUTemp = nvidia()
		}
		n++
		s.mu.Lock()
		s.cur = st
		s.mu.Unlock()
	}
}

type cpuT struct{ idle, total uint64 }

func nvidia() (util, temp float64) {
	out, err := procutil.Hide(exec.Command("nvidia-smi", "--query-gpu=utilization.gpu,temperature.gpu", "--format=csv,noheader,nounits")).Output()
	if err != nil {
		return -1, -1
	}
	line := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
	p := strings.Split(line, ",")
	if len(p) < 2 {
		return -1, -1
	}
	u, e1 := strconv.ParseFloat(strings.TrimSpace(p[0]), 64)
	t, e2 := strconv.ParseFloat(strings.TrimSpace(p[1]), 64)
	if e1 != nil || e2 != nil {
		return -1, -1
	}
	return u, t
}
