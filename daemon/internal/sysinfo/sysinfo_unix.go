//go:build !windows

package sysinfo

import (
	"os"
	"strconv"
	"strings"
)

type cpuState struct {
	prevTotal uint64
	prevIdle  uint64
	have      bool
}

func (c *cpuState) sample() (cpuPct float64, ramUsedMB, ramTotalMB uint64) {
	ramUsedMB, ramTotalMB = sampleRAMUnix()
	cpuPct = c.sampleCPUUnix()
	return cpuPct, ramUsedMB, ramTotalMB
}

func sampleRAMUnix() (usedMB, totalMB uint64) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	return parseProcMeminfo(string(b))
}

func parseProcMeminfo(data string) (usedMB, totalMB uint64) {
	var totalKB, availKB, freeKB, buffersKB, cachedKB uint64
	var hasAvail bool
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB = v
		case "MemAvailable:":
			availKB = v
			hasAvail = true
		case "MemFree:":
			freeKB = v
		case "Buffers:":
			buffersKB = v
		case "Cached:":
			cachedKB = v
		}
	}
	if totalKB == 0 {
		return 0, 0
	}
	if !hasAvail {
		availKB = freeKB + buffersKB + cachedKB
	}
	totalMB = totalKB / 1024
	if totalKB >= availKB {
		usedMB = (totalKB - availKB) / 1024
	}
	return usedMB, totalMB
}

func (c *cpuState) sampleCPUUnix() float64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	total, idle, ok := parseProcStat(string(b))
	if !ok {
		return 0
	}
	var pct float64
	if c.have && total >= c.prevTotal && idle >= c.prevIdle {
		dTotal := total - c.prevTotal
		dIdle := idle - c.prevIdle
		if dTotal > 0 && dTotal >= dIdle {
			pct = float64(dTotal-dIdle) * 100.0 / float64(dTotal)
		}
	}
	c.prevTotal = total
	c.prevIdle = idle
	c.have = true
	return pct
}

func parseProcStat(data string) (total, idle uint64, ok bool) {
	for _, line := range strings.Split(data, "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		var vals []uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return 0, 0, false
			}
			vals = append(vals, v)
			total += v
		}
		idle = vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait
		}
		return total, idle, true
	}
	return 0, 0, false
}
