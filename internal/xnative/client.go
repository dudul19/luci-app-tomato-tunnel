package xnative

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
)

const DefaultUA = "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"

type Config struct {
	Proto      string
	ID         string
	Net        string
	Path       string
	Host       string
	Service    string
	Mode       string
	TLS        bool
	SNI        string
	Insecure   bool
	PinSHA256  string
	VerifyName string
	UA         string
	Dial       func(ctx context.Context) (net.Conn, error)
}

type Client struct {
	cfg  Config
	id   [16]byte
	tkey []byte
	mu   sync.Mutex
	h1   *http.Transport
	h2   *http.Transport
}

func New(cfg Config) (*Client, error) {
	cfg.Proto = strings.ToLower(cfg.Proto)
	cfg.Net = strings.ToLower(cfg.Net)
	if cfg.Net == "" || cfg.Net == "raw" {
		cfg.Net = "tcp"
	}
	if cfg.Net == "splithttp" {
		cfg.Net = "xhttp"
	}
	if cfg.Dial == nil {
		return nil, errors.New("no dialer")
	}
	c := &Client{cfg: cfg}
	switch cfg.Proto {
	case "vless", "vmess":
		id, err := ParseID(cfg.ID)
		if err != nil {
			return nil, err
		}
		c.id = id
	case "trojan":
		if cfg.ID == "" {
			return nil, errors.New("Trojan: empty password")
		}
		c.tkey = trojanKey(cfg.ID)
	default:
		return nil, errors.New("unsupported protocol " + cfg.Proto)
	}
	switch cfg.Net {
	case "tcp", "ws", "httpupgrade", "grpc", "xhttp":
	default:
		return nil, errors.New("unsupported transport " + cfg.Net)
	}
	return c, nil
}

func (c *Client) ua() string {
	if c.cfg.UA != "" {
		return c.cfg.UA
	}
	return DefaultUA
}

func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.h1 != nil {
		c.h1.CloseIdleConnections()
	}
	if c.h2 != nil {
		c.h2.CloseIdleConnections()
	}
}

func (c *Client) transport(ctx context.Context) (net.Conn, error) {
	switch c.cfg.Net {
	case "grpc":
		return c.grpc(ctx)
	case "xhttp":
		if c.cfg.Mode == "stream-one" || c.cfg.Mode == "stream-up" {
			return c.streamOne(ctx)
		}
		return c.packetUp(ctx)
	}
	base, err := c.dialTLS(ctx, "http/1.1")
	if err != nil {
		return nil, err
	}
	var conn net.Conn
	switch c.cfg.Net {
	case "ws":
		conn, err = c.upgrade(ctx, base, true)
	case "httpupgrade":
		conn, err = c.upgrade(ctx, base, false)
	default:
		return base, nil
	}
	if err != nil {
		base.Close()
		return nil, err
	}
	return conn, nil
}

func (c *Client) open(ctx context.Context, cmd byte, a Addr) (net.Conn, error) {
	t, err := c.transport(ctx)
	if err != nil {
		return nil, err
	}
	switch c.cfg.Proto {
	case "vless":
		h := vlessHeader(c.id, cmd, a)
		if _, err := t.Write(h); err != nil {
			t.Close()
			return nil, err
		}
		return &vlessConn{Conn: t}, nil
	case "trojan":
		tc := 1
		if cmd == 2 {
			tc = 3
		}
		if _, err := t.Write(trojanHeader(c.tkey, byte(tc), a)); err != nil {
			t.Close()
			return nil, err
		}
		return t, nil
	default:
		s := newVmess(c.id)
		if _, err := t.Write(s.header(cmd, a)); err != nil {
			t.Close()
			return nil, err
		}
		return newVmessConn(t, s, cmd == 2), nil
	}
}

func (c *Client) DialTCP(ctx context.Context, addr string) (net.Conn, error) {
	a, err := ParseAddr(addr)
	if err != nil {
		return nil, err
	}
	return c.open(ctx, 1, a)
}
