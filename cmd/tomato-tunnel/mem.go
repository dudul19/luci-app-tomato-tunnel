package main

import (
	"bufio"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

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
