package slowdns

import (
	"math/rand"
	"testing"
	"time"
)

func simBoost(loss float64, dur time.Duration) []int {
	f := newBoostFlight()
	rng := rand.New(rand.NewSource(1))
	now := time.Unix(1000, 0)
	rtt := 300 * time.Millisecond
	type q struct {
		at   time.Time
		lost bool
	}
	var pend []q
	step := 5 * time.Millisecond
	var caps []int
	for i := 0; i < int(dur/step); i++ {
		now = now.Add(step)
		for len(pend) > 0 && now.Sub(pend[0].at) >= rtt {
			p := pend[0]
			pend = pend[1:]
			if !p.lost {
				f.answered()
			}
		}
		f.mu.Lock()
		f.expire(now)
		for len(f.sent) < int(f.cap) {
			f.sent = append(f.sent, now)
			lost := rng.Float64() < loss
			pend = append(pend, q{now, lost})
		}
		f.mu.Unlock()
		if i%int(10*time.Second/step) == 0 {
			caps = append(caps, int(f.cap))
		}
	}
	return caps
}

func TestFlightKeepsLimitWithSmallLoss(t *testing.T) {
	for _, loss := range []float64{0.01, 0.03} {
		caps := simBoost(loss, 5*time.Minute)
		t.Logf("loss %.0f%%: %v", loss*100, caps)
		if last := caps[len(caps)-1]; last < boostMax/2 {
			t.Fatalf("loss %.0f%%: limit fell to %d", loss*100, last)
		}
	}
}

func TestFlightBacksOffOnHeavyLoss(t *testing.T) {
	caps := simBoost(0.2, 2*time.Minute)
	t.Logf("loss 20%%: %v", caps)
	if last := caps[len(caps)-1]; last > boostMin*2 {
		t.Fatalf("limit stayed at %d with 20%% loss", last)
	}
}
