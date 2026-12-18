package xnative

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

func (c *Client) h2Transport() *http.Transport {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.h2 != nil {
		return c.h2
	}
	var p http.Protocols
	tr := &http.Transport{
		DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return c.cfg.Dial(ctx) },
		MaxIdleConns:        4,
		IdleConnTimeout:     2 * time.Minute,
		TLSHandshakeTimeout: 20 * time.Second,
		DisableCompression:  true,
	}
	if c.cfg.TLS {
		p.SetHTTP2(true)
		tr.TLSClientConfig = c.tlsConfig("h2")
	} else {
		p.SetUnencryptedHTTP2(true)
	}
	tr.Protocols = &p
	c.h2 = tr
	return tr
}

func (c *Client) h1Transport() *http.Transport {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.h1 != nil {
		return c.h1
	}
	var p http.Protocols
	p.SetHTTP1(true)
	tr := &http.Transport{
		DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return c.cfg.Dial(ctx) },
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     time.Minute,
		TLSHandshakeTimeout: 20 * time.Second,
		DisableCompression:  true,
		Protocols:           &p,
	}
	if c.cfg.TLS {
		tr.TLSClientConfig = c.tlsConfig("http/1.1")
	}
	c.h1 = tr
	return tr
}

func (c *Client) scheme() string {
	if c.cfg.TLS {
		return "https"
	}
	return "http"
}

type h2Conn struct {
	pw     *io.PipeWriter
	ready  chan struct{}
	body   io.ReadCloser
	err    error
	cancel context.CancelFunc
	grpc   bool
	once   sync.Once
	rmu    sync.Mutex
	left   int
	pend   []byte
	wmu    sync.Mutex
}

func (c *Client) openH2(ctx context.Context, url string, hdr http.Header, grpc bool) (net.Conn, error) {
	pr, pw := io.Pipe()
	sctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(sctx, "POST", url, pr)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header = hdr
	req.ContentLength = -1
	h := &h2Conn{pw: pw, ready: make(chan struct{}), cancel: cancel, grpc: grpc}
	tr := c.h2Transport()
	go func() {
		resp, err := tr.RoundTrip(req)
		if err == nil && resp.StatusCode != 200 {
			resp.Body.Close()
			err = fmt.Errorf("server replied %s (check service name / path)", resp.Status)
		}
		if err != nil {
			h.err = err
			pr.CloseWithError(err)
		} else {
			h.body = resp.Body
		}
		close(h.ready)
	}()
	go func() {
		select {
		case <-ctx.Done():
		case <-h.ready:
		}
	}()
	return h, nil
}

func (h *h2Conn) wait() error {
	<-h.ready
	return h.err
}

func (h *h2Conn) Read(b []byte) (int, error) {
	if err := h.wait(); err != nil {
		return 0, err
	}
	h.rmu.Lock()
	defer h.rmu.Unlock()
	if !h.grpc {
		return h.body.Read(b)
	}
	for len(h.pend) == 0 {
		if err := h.nextMsg(); err != nil {
			return 0, err
		}
	}
	n := copy(b, h.pend)
	h.pend = h.pend[n:]
	return n, nil
}

func (h *h2Conn) nextMsg() error {
	var hd [5]byte
	if _, err := io.ReadFull(h.body, hd[:]); err != nil {
		return err
	}
	n := int(binary.BigEndian.Uint32(hd[1:]))
	if n > 1<<24 {
		return errors.New("gRPC: message too big")
	}
	m := make([]byte, n)
	if _, err := io.ReadFull(h.body, m); err != nil {
		return err
	}
	i := 0
	for i < len(m) {
		tag := m[i]
		i++
		v, k := binary.Uvarint(m[i:])
		if k <= 0 {
			return errors.New("gRPC: bad message")
		}
		i += k
		switch tag & 7 {
		case 2:
			if i+int(v) > len(m) {
				return errors.New("gRPC: bad message")
			}
			if tag>>3 == 1 {
				h.pend = append(h.pend, m[i:i+int(v)]...)
			}
			i += int(v)
		case 0:
		default:
			return errors.New("gRPC: bad message")
		}
	}
	return nil
}

func (h *h2Conn) Write(p []byte) (int, error) {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	if !h.grpc {
		return h.pw.Write(p)
	}
	n := 0
	for n < len(p) {
		m := len(p) - n
		if m > 16*1024 {
			m = 16 * 1024
		}
		f := make([]byte, 5, 16+m)
		f = append(f, 0x0a)
		f = binary.AppendUvarint(f, uint64(m))
		f = append(f, p[n:n+m]...)
		binary.BigEndian.PutUint32(f[1:5], uint32(len(f)-5))
		if _, err := h.pw.Write(f); err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func (h *h2Conn) CloseWrite() error { return h.pw.Close() }

func (h *h2Conn) Close() error {
	h.once.Do(func() {
		h.pw.Close()
		h.cancel()
		go func() {
			<-h.ready
			if h.body != nil {
				h.body.Close()
			}
		}()
	})
	return nil
}

type fakeAddr struct{}

func (fakeAddr) Network() string { return "tcp" }
func (fakeAddr) String() string  { return "0.0.0.0:0" }

func (h *h2Conn) LocalAddr() net.Addr                { return fakeAddr{} }
func (h *h2Conn) RemoteAddr() net.Addr               { return fakeAddr{} }
func (h *h2Conn) SetDeadline(t time.Time) error      { return nil }
func (h *h2Conn) SetReadDeadline(t time.Time) error  { return nil }
func (h *h2Conn) SetWriteDeadline(t time.Time) error { return nil }

func (c *Client) grpc(ctx context.Context) (net.Conn, error) {
	svc := c.cfg.Service
	path := ""
	switch {
	case strings.HasPrefix(svc, "/"):
		path = svc
		if i := strings.Index(path, "|"); i > 0 {
			path = path[:i]
		}
	case svc == "":
		path = "/GunService/Tun"
	default:
		path = "/" + svc + "/Tun"
	}
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/grpc")
	hdr.Set("Te", "trailers")
	hdr.Set("User-Agent", "grpc-go/1.70.0")
	return c.openH2(ctx, c.scheme()+"://"+c.cfg.Host+path, hdr, true)
}

func padding() string {
	var b [2]byte
	rand.Read(b[:])
	return strings.Repeat("X", 100+int(binary.BigEndian.Uint16(b[:]))%900)
}

func (c *Client) xbase() (string, string) {
	p := c.cfg.Path
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	q := ""
	if i := strings.Index(p, "?"); i >= 0 {
		p, q = p[:i], p[i+1:]
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p, q
}

func withQuery(p, q string) string {
	if q == "" {
		return p
	}
	return p + "?" + q
}

func (c *Client) xhdr(base string) http.Header {
	hdr := http.Header{}
	hdr.Set("User-Agent", c.ua())
	hdr.Set("Referer", c.scheme()+"://"+c.cfg.Host+base+"?x_padding="+padding())
	return hdr
}

func (c *Client) streamOne(ctx context.Context) (net.Conn, error) {
	p, q := c.xbase()
	hdr := c.xhdr(p)
	hdr.Set("Content-Type", "application/grpc")
	return c.openH2(ctx, c.scheme()+"://"+c.cfg.Host+withQuery(p, q), hdr, false)
}
