package xnative

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

func newSID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

type packetUp struct {
	c      *Client
	base   string
	query  string
	sid    string
	body   io.ReadCloser
	q      chan []byte
	done   chan struct{}
	once   sync.Once
	ctx    context.Context
	cancel context.CancelFunc
	err    error
}

const xMaxPost = 512 * 1024

func (c *Client) packetUp(ctx context.Context) (net.Conn, error) {
	p, q := c.xbase()
	x := &packetUp{c: c, base: p, query: q, sid: newSID(), q: make(chan []byte, 256), done: make(chan struct{})}
	x.ctx, x.cancel = context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(x.ctx, "GET", c.scheme()+"://"+c.cfg.Host+withQuery(p+x.sid, q), nil)
	if err != nil {
		x.cancel()
		return nil, err
	}
	req.Header = c.xhdr(p)
	tr := c.h1Transport()
	type res struct {
		r   *http.Response
		err error
	}
	ch := make(chan res, 1)
	go func() {
		r, err := tr.RoundTrip(req)
		ch <- res{r, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			x.cancel()
			return nil, r.err
		}
		if r.r.StatusCode != 200 {
			r.r.Body.Close()
			x.cancel()
			return nil, fmt.Errorf("XHTTP: server replied %s (check path and host)", r.r.Status)
		}
		x.body = r.r.Body
	case <-ctx.Done():
		x.cancel()
		return nil, ctx.Err()
	}
	go x.sendLoop()
	return x, nil
}

func (x *packetUp) sendLoop() {
	defer x.Close()
	tr := x.c.h1Transport()
	var seq int64
	for {
		var first []byte
		select {
		case first = <-x.q:
		case <-x.done:
			return
		}
		buf := bytes.NewBuffer(first)
		time.Sleep(30 * time.Millisecond)
	more:
		for buf.Len() < xMaxPost {
			select {
			case b := <-x.q:
				buf.Write(b)
			default:
				break more
			}
		}
		data := buf.Bytes()
		var err error
		for try := 0; try < 3; try++ {
			req, _ := http.NewRequestWithContext(x.ctx, "POST", x.c.scheme()+"://"+x.c.cfg.Host+withQuery(x.base+x.sid+"/"+strconv.FormatInt(seq, 10), x.query), bytes.NewReader(data))
			req.Header = x.c.xhdr(x.base)
			req.Header.Set("Content-Type", "application/octet-stream")
			var r *http.Response
			r, err = tr.RoundTrip(req)
			if err == nil {
				io.Copy(io.Discard, r.Body)
				r.Body.Close()
				if r.StatusCode != 200 {
					err = fmt.Errorf("XHTTP upload: %s", r.Status)
				}
			}
			if err == nil || x.ctx.Err() != nil {
				break
			}
		}
		if err != nil {
			x.err = err
			return
		}
		seq++
	}
}

func (x *packetUp) Read(b []byte) (int, error) { return x.body.Read(b) }

func (x *packetUp) Write(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	p := append([]byte(nil), b...)
	select {
	case x.q <- p:
		return len(b), nil
	case <-x.done:
		if x.err != nil {
			return 0, x.err
		}
		return 0, net.ErrClosed
	}
}

func (x *packetUp) Close() error {
	x.once.Do(func() {
		close(x.done)
		x.cancel()
		x.body.Close()
	})
	return nil
}

func (x *packetUp) CloseWrite() error                  { return nil }
func (x *packetUp) LocalAddr() net.Addr                { return fakeAddr{} }
func (x *packetUp) RemoteAddr() net.Addr               { return fakeAddr{} }
func (x *packetUp) SetDeadline(t time.Time) error      { return nil }
func (x *packetUp) SetReadDeadline(t time.Time) error  { return nil }
func (x *packetUp) SetWriteDeadline(t time.Time) error { return nil }
