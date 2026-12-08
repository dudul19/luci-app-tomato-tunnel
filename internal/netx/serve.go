package netx

import (
	"errors"
	"net"
	"time"
)

// Serve accepts until the listener is closed. A temporary error (most often
// "too many open files" under load) used to end the loop for good, leaving a
// tunnel that looks connected but takes no new connections; now it backs off
// briefly and keeps going.
func Serve(ln net.Listener, handle func(net.Conn)) {
	var wait time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if wait == 0 {
				wait = 5 * time.Millisecond
			} else if wait *= 2; wait > time.Second {
				wait = time.Second
			}
			time.Sleep(wait)
			continue
		}
		wait = 0
		go handle(c)
	}
}
