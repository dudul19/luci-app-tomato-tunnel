package main

import (
	"bufio"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// tuneMemory keeps the Go heap small on routers. Go's default (GOGC=100)
// lets the heap grow to twice what is live, which is wasteful on a 128 or
// 256 MB box shared with dnsmasq, LuCI and the firewall. A soft limit of a
// third of the RAM (at least 48 MB) makes the collector work harder before
// the kernel OOM killer would step in. GOGC / GOMEMLIMIT in the environment
// still win, and child processes (Xray, the TUN helper) are not affected.
func tuneMemory() {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	total := memTotal()
	if total <= 0 {
		return
	}
	if total <= 256<<20 {
		debug.SetGCPercent(50)
	}
	limit := total / 3
	if limit < 48<<20 {
		limit = 48 << 20
	}
	debug.SetMemoryLimit(limit)
}

func memTotal() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		x := strings.Fields(sc.Text())
		if len(x) >= 2 && x[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(x[1], 10, 64)
			return kb << 10
		}
	}
	return 0
}
