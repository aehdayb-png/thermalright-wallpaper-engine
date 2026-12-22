//go:build !windows

package sysinfo

import (
	"os"
	"strconv"
	"strings"
)

func cpuTimes() cpuT {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuT{}
	}
	f := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	var total, idle uint64
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	return cpuT{idle: idle, total: total}
}

func ramPercent() float64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return -1
	}
	var tot, av float64
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "MemTotal:":
			tot = v
		case "MemAvailable:":
			av = v
		}
	}
	if tot == 0 {
		return -1
	}
	return 100 * (tot - av) / tot
}
