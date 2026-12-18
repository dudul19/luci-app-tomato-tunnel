package daemon

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type wsServerConn struct {
	c    net.Conn
	rw   *bufio.ReadWriter
	mu   sync.Mutex
	done chan struct{}
	once sync.Once
}

func isWS(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func wsAccept(w http.ResponseWriter, r *http.Request) (*wsServerConn, error) {
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "bad websocket request", 400)
		return nil, io.EOF
	}
	h, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no hijack", 500)
		return nil, io.EOF
	}
	c, rw, err := h.Hijack()
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
		base64.StdEncoding.EncodeToString(sum[:]) + "\r\n\r\n")
	if err := rw.Flush(); err != nil {
		c.Close()
		return nil, err
	}
	ws := &wsServerConn{c: c, rw: rw, done: make(chan struct{})}
	go ws.readLoop()
	return ws, nil
}

func (ws *wsServerConn) readLoop() {
	defer ws.Close()
	for {
		var h [2]byte
		if _, err := io.ReadFull(ws.rw, h[:]); err != nil {
			return
		}
		n := uint64(h[1] & 127)
		switch n {
		case 126:
			var e [2]byte
			if _, err := io.ReadFull(ws.rw, e[:]); err != nil {
				return
			}
			n = uint64(binary.BigEndian.Uint16(e[:]))
		case 127:
			var e [8]byte
			if _, err := io.ReadFull(ws.rw, e[:]); err != nil {
				return
			}
			n = binary.BigEndian.Uint64(e[:])
		}
		if n > 1<<20 {
			return
		}
		var mask [4]byte
		if h[1]&128 != 0 {
			if _, err := io.ReadFull(ws.rw, mask[:]); err != nil {
				return
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(ws.rw, p); err != nil {
			return
		}
		for i := range p {
			p[i] ^= mask[i&3]
		}
		switch h[0] & 15 {
		case 8:
			ws.frame(8, nil)
			return
		case 9:
			ws.frame(10, p)
		}
	}
}

func (ws *wsServerConn) frame(op byte, p []byte) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	b := []byte{0x80 | op}
	switch n := len(p); {
	case n < 126:
		b = append(b, byte(n))
	case n < 65536:
		b = append(b, 126)
		b = binary.BigEndian.AppendUint16(b, uint16(n))
	default:
		b = append(b, 127)
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	ws.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := ws.rw.Write(append(b, p...)); err != nil {
		return err
	}
	return ws.rw.Flush()
}

func (ws *wsServerConn) Text(p []byte) error { return ws.frame(1, p) }

func (ws *wsServerConn) Done() <-chan struct{} { return ws.done }

func (ws *wsServerConn) Close() {
	ws.once.Do(func() {
		close(ws.done)
		ws.c.Close()
	})
}
