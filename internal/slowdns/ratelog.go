package slowdns

import (
	"log"
	"sync"
	"time"
)

var (
	rlMu   sync.Mutex
	rlLast = map[string]time.Time{}
	rlSkip = map[string]int{}
)

const rlEvery = 10 * time.Second

func logEvery(key, format string, a ...any) {
	rlMu.Lock()
	now := time.Now()
	if now.Sub(rlLast[key]) < rlEvery {
		rlSkip[key]++
		rlMu.Unlock()
		return
	}
	skipped := rlSkip[key]
	rlLast[key], rlSkip[key] = now, 0
	rlMu.Unlock()
	if skipped > 0 {
		format += " (+%d more)"
		a = append(a, skipped)
	}
	log.Printf(format, a...)
}
