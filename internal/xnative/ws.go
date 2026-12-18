package xnative

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var reED = regexp.MustCompile(`[?&]ed=\d+`)

func cleanPath(p string) string {
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return reED.ReplaceAllString(p, "")
}

type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }
func (b *bufConn) CloseWrite() error          { return closeWrite(b.Conn) }

type httpHead struct {
	Status string
	Code   int
	Header textproto.MIMEHeader
}

func readHead(r *bufio.Reader) (*httpHead, error) {
	tp := textproto.NewReader(r)
	l, err := tp.ReadLine()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("connection closed by server")
		}
		return nil, err
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil && len(h) == 0 && !errors.Is(err, io.EOF) {
		return nil, err
	}
	code := 0
	if f := strings.Fields(l); len(f) >= 2 {
		code, _ = strconv.Atoi(f[1])
	}
	return &httpHead{Status: l, Code: code, Header: h}, nil
}

func (c *Client) upgrade(ctx context.Context, base net.Conn, ws bool) (net.Conn, error) {
	if dl, ok := ctx.Deadline(); ok {
		base.SetDeadline(dl)
		defer base.SetDeadline(time.Time{})
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n", cleanPath(c.cfg.Path), c.cfg.Host, c.ua())
	if ws {
		k := make([]byte, 16)
		rand.Read(k)
		fmt.Fprintf(&sb, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", base64.StdEncoding.EncodeToString(k))
	}
	sb.WriteString("\r\n")
	if _, err := io.WriteString(base, sb.String()); err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(base, 32*1024)
	h, err := readHead(br)
	if err != nil {
		return nil, err
	}
	if h.Code != 101 {
		return nil, fmt.Errorf("server replied %s (expected 101, check path and host)", h.Status)
	}
	if !ws {
		return &bufConn{Conn: base, r: br}, nil
	}
	return &wsConn{Conn: base, r: br}, nil
}

type wsConn struct {
	net.Conn
	r    *bufio.Reader
	rmu  sync.Mutex
	left int64
	eof  bool
	wmu  sync.Mutex
	wbuf []byte
}

func (w *wsConn) Read(b []byte) (int, error) {
	w.rmu.Lock()
	defer w.rmu.Unlock()
	for w.left == 0 {
		if w.eof {
			return 0, io.EOF
		}
		if err := w.nextFrame(); err != nil {
			return 0, err
		}
	}
	if int64(len(b)) > w.left {
		b = b[:w.left]
	}
	n, err := w.r.Read(b)
	w.left -= int64(n)
	return n, err
}

func (w *wsConn) nextFrame() error {
	var h [2]byte
	if _, err := io.ReadFull(w.r, h[:]); err != nil {
		return err
	}
	n := int64(h[1] & 127)
	switch n {
	case 126:
		var e [2]byte
		if _, err := io.ReadFull(w.r, e[:]); err != nil {
			return err
		}
		n = int64(binary.BigEndian.Uint16(e[:]))
	case 127:
		var e [8]byte
		if _, err := io.ReadFull(w.r, e[:]); err != nil {
			return err
		}
		n = int64(binary.BigEndian.Uint64(e[:]))
	}
	var mask []byte
	if h[1]&128 != 0 {
		mask = make([]byte, 4)
		if _, err := io.ReadFull(w.r, mask); err != nil {
			return err
		}
	}
	switch h[0] & 15 {
	case 0, 1, 2:
		if mask != nil {
			return errors.New("websocket: masked frame from server")
		}
		w.left = n
	case 8:
		w.eof = true
		return io.EOF
	case 9:
		p := make([]byte, n)
		if _, err := io.ReadFull(w.r, p); err != nil {
			return err
		}
		w.wmu.Lock()
		err := w.frame(10, p)
		w.wmu.Unlock()
		return err
	default:
		if _, err := io.CopyN(io.Discard, w.r, n); err != nil {
			return err
		}
	}
	return nil
}

func (w *wsConn) frame(op byte, p []byte) error {
	b := w.wbuf[:0]
	b = append(b, 0x80|op)
	switch n := len(p); {
	case n < 126:
		b = append(b, 0x80|byte(n))
	case n < 65536:
		b = append(b, 0x80|126)
		b = binary.BigEndian.AppendUint16(b, uint16(n))
	default:
		b = append(b, 0x80|127)
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	var m [4]byte
	rand.Read(m[:])
	b = append(b, m[:]...)
	off := len(b)
	b = append(b, p...)
	q := b[off:]
	for i := range q {
		q[i] ^= m[i&3]
	}
	w.wbuf = b
	_, err := w.Conn.Write(b)
	return err
}

func (w *wsConn) Write(p []byte) (int, error) {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	n := 0
	for n < len(p) {
		m := len(p) - n
		if m > 32*1024 {
			m = 32 * 1024
		}
		if err := w.frame(2, p[n:n+m]); err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func (w *wsConn) CloseWrite() error { return nil }

func (w *wsConn) Close() error {
	w.wmu.Lock()
	w.Conn.SetWriteDeadline(time.Now().Add(time.Second))
	w.frame(8, nil)
	w.wmu.Unlock()
	return w.Conn.Close()
}
