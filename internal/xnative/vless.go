package xnative

import (
	"io"
	"net"
	"sync"
)

func vlessHeader(id [16]byte, cmd byte, a Addr) []byte {
	b := make([]byte, 0, 64)
	b = append(b, 0)
	b = append(b, id[:]...)
	b = append(b, 0, cmd)
	return a.vless(b)
}

type vlessConn struct {
	net.Conn
	once sync.Once
	err  error
}

func (c *vlessConn) Read(b []byte) (int, error) {
	c.once.Do(func() {
		h := make([]byte, 2)
		if _, c.err = io.ReadFull(c.Conn, h); c.err != nil {
			return
		}
		if h[1] > 0 {
			_, c.err = io.CopyN(io.Discard, c.Conn, int64(h[1]))
		}
	})
	if c.err != nil {
		return 0, c.err
	}
	return c.Conn.Read(b)
}

func (c *vlessConn) CloseWrite() error { return closeWrite(c.Conn) }
