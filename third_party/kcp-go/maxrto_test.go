package kcp

import (
	"testing"
	"time"
)

func TestMaxRTO(t *testing.T) {
	k := NewKCP(1, func(buf []byte, size int) {})
	k.update_ack(5000)
	if k.rx_rto <= 3000 {
		t.Fatalf("no cap: rx_rto %d", k.rx_rto)
	}
	k = NewKCP(1, func(buf []byte, size int) {})
	k.maxRTO = 1000
	k.update_ack(5000)
	if k.rx_rto != 1000 {
		t.Fatalf("cap: rx_rto %d, want 1000", k.rx_rto)
	}
	k = NewKCP(1, func(buf []byte, size int) {})
	k.maxRTO = 60
	k.rx_rto = 40
	k.Send([]byte("x"))
	for i := 0; i < 12; i++ {
		k.flush(false)
		time.Sleep(25 * time.Millisecond)
	}
	if r := k.snd_buf[0].rto; r > 60 {
		t.Fatalf("segment rto %d, want <= 60", r)
	}
	if x := k.snd_buf[0].xmit; x < 4 {
		t.Fatalf("xmit %d", x)
	}
}

func TestNoEarlyRetrans(t *testing.T) {
	for _, off := range []bool{false, true} {
		k := NewKCP(1, func(buf []byte, size int) {})
		k.noEarlyRetrans = off
		k.NoDelay(0, 100, 0, 1)
		k.snd_wnd, k.rmt_wnd = 2, 2
		k.Send([]byte("a"))
		k.Send([]byte("b"))
		k.Send([]byte("c"))
		k.flush(false) // sn 0,1 sent, window full
		k.snd_buf[0].fastack = 1 // as if sn 1 was acked first
		before := k.snd_buf[0].xmit
		k.flush(false)
		resent := k.snd_buf[0].xmit > before
		if resent == off {
			t.Fatalf("noEarlyRetrans=%v: resent=%v", off, resent)
		}
	}
}
