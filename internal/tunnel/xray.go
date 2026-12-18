package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/netx"
	"github.com/dudul19/tomato-tunnel/internal/xnative"
)

const IdleTCP = time.Hour

type XrayOpts struct {
	CheckURL string
}

var ErrReality = errors.New("REALITY is no longer supported (since 1.9.0). Edit the account and set Security to TLS or None")

type xrayConn struct {
	c      *xnative.Client
	mu     sync.Mutex
	live   map[any]func()
	closed bool
	fails  atomic.Int32
	verify atomic.Bool
}

func (x *xrayConn) track(k any, stop func()) bool {
	if x == nil {
		return true
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return false
	}
	x.live[k] = stop
	return true
}

func (x *xrayConn) untrack(k any) {
	if x == nil {
		return
	}
	x.mu.Lock()
	delete(x.live, k)
	x.mu.Unlock()
}

func (x *xrayConn) stop() {
	x.mu.Lock()
	x.closed = true
	live := x.live
	x.live = map[any]func(){}
	x.mu.Unlock()
	for _, f := range live {
		f()
	}
	x.c.Close()
}

func (p *Pool) IsXray() bool { return p.P.Type == "xray" }

func xrayHostSNI(pr config.Profile) (host, sni string) {
	host, sni = pr.XHost, pr.SNI
	if sni == "" && pr.XSec == "tls" {
		sni = host
		if sni == "" && net.ParseIP(pr.Host) == nil {
			sni = pr.Host
		}
	}
	if host == "" {
		host = sni
		if host == "" {
			host = pr.Host
		}
	}
	return host, sni
}

func (p *Pool) connectXray(ctx context.Context) error {
	pr := p.P
	if pr.XSec == "reality" {
		return ErrReality
	}
	p.Log.Infof("connect", "Profile %s: %s", pr.Name, pr.Label())
	wait := 30 * time.Second
	if pr.UseDNS {
		wait = 75 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	t0 := time.Now()
	nd := p.dialer.netDialer()
	target := ""
	switch {
	case pr.UseDNS:
		fwd, err := p.slowDNSForward(cctx)
		if err != nil {
			return err
		}
		pr, nd = xrayOverDNS(pr, fwd), &net.Dialer{Timeout: 15 * time.Second}
		target = net.JoinHostPort(pr.Host, strconv.Itoa(pr.Port))
	case pr.XPay:
		xr, err := p.payloadForward(cctx, pr)
		if err != nil {
			return err
		}
		pr, nd = xr, &net.Dialer{Timeout: 15 * time.Second}
		target = net.JoinHostPort(pr.Host, strconv.Itoa(pr.Port))
	default:
		ip := pr.Host
		if net.ParseIP(ip) == nil {
			r, err := p.dialer.resolve(cctx, pr.Host)
			if err != nil {
				return fmt.Errorf("resolve %s: %v", pr.Host, err)
			}
			ip = r
			p.Log.Infof("xray", "Server %s is %s", pr.Host, ip)
		}
		target = net.JoinHostPort(ip, strconv.Itoa(pr.Port))
	}
	host, sni := xrayHostSNI(pr)
	id := pr.UUID
	if pr.XProto == "trojan" {
		id = pr.Pass
	}
	cl, err := xnative.New(xnative.Config{
		Proto: pr.XProto, ID: id, Net: pr.XNet, Path: pr.XPath, Host: host, Service: pr.XService, Mode: pr.XMode,
		TLS: pr.XSec == "tls", SNI: sni, Insecure: pr.Insecure, PinSHA256: pr.PCS, VerifyName: pr.VCN,
		Dial: func(ctx context.Context) (net.Conn, error) { return nd.DialContext(ctx, "tcp", target) },
	})
	if err != nil {
		return fmt.Errorf("Xray: %v", err)
	}
	x := &xrayConn{c: cl, live: map[any]func(){}}
	p.mu.Lock()
	closed := p.closed
	if !closed {
		p.xr = x
	}
	p.mu.Unlock()
	if closed {
		cl.Close()
		return ErrNoSession
	}
	if pr.UseDNS {
		p.Log.Infof("xray", "Connecting to %s through SlowDNS", p.P.Host)
	} else {
		p.Log.Infof("xray", "Connecting to %s:%d", p.P.Host, p.P.Port)
	}
	var lastErr error
	for try := 0; try < 3 && cctx.Err() == nil; try++ {
		if lastErr = p.xrayCheck(cctx); lastErr == nil {
			break
		}
		p.Log.Debugf("xray", "check %d: %v", try+1, lastErr)
		select {
		case <-cctx.Done():
		case <-time.After(time.Second):
		}
	}
	if lastErr == nil && cctx.Err() != nil {
		lastErr = cctx.Err()
	}
	if lastErr != nil {
		p.mu.Lock()
		p.xr = nil
		p.mu.Unlock()
		x.stop()
		return fmt.Errorf("Xray: no answer through the server. Check UUID/password, path, SNI and security (%v)", lastErr)
	}
	p.Log.Okf("xray", "%s connected in %d ms", p.P.XrayLabel(), time.Since(t0).Milliseconds())
	p.Info = &HandshakeInfo{Banner: "Xray " + p.P.XrayLabel(), Kex: p.P.XSec}
	return nil
}

func (p *Pool) xrayCheck(ctx context.Context) error {
	url := p.X.CheckURL
	if url == "" {
		url = "http://cp.cloudflare.com/generate_204"
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, a string) (net.Conn, error) { return p.dialXrayCtx(ctx, a, false) }, DisableKeepAlives: true}
	cl := &http.Client{Transport: tr, Timeout: p.CheckTimeout(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	return nil
}

func xrayOverDNS(pr config.Profile, fwd int) config.Profile {
	if pr.XHost == "" {
		pr.XHost = pr.Host
		if pr.XHost == "" {
			pr.XHost = pr.DNSDomain
		}
	}
	pr.Host, pr.Port = "127.0.0.1", fwd
	pr.XSec, pr.XFlow = "none", ""
	return pr
}

func (p *Pool) XrayPort() int { return 0 }

func (p *Pool) xrayClient() *xrayConn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.xr
}

func (p *Pool) dialXray(addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 20*time.Second)
	defer cancel()
	return p.dialXrayCtx(ctx, addr, true)
}

func (p *Pool) dialXrayCtx(ctx context.Context, addr string, watch bool) (net.Conn, error) {
	x := p.xrayClient()
	if x == nil {
		return nil, ErrNoSession
	}
	c, err := x.c.DialTCP(ctx, addr)
	if err != nil {
		if watch && x.fails.Add(1) >= 4 {
			p.xrayVerify(x)
		}
		return nil, err
	}
	x.fails.Store(0)
	if !x.track(c, func() { c.Close() }) {
		c.Close()
		return nil, ErrNoSession
	}
	p.streams.Add(1)
	return &countConn{Conn: c, p: p, xr: x}, nil
}

func (p *Pool) xrayVerify(x *xrayConn) {
	if !x.verify.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer x.verify.Store(false)
		var err error
		for try := 0; try < 2; try++ {
			ctx, cancel := context.WithTimeout(p.ctx, p.CheckTimeout()+5*time.Second)
			err = p.xrayCheck(ctx)
			cancel()
			if err == nil {
				x.fails.Store(0)
				return
			}
		}
		if p.ctx.Err() != nil {
			return
		}
		p.Log.Warnf("xray", "Server stopped answering: %v", err)
		p.kill()
	}()
}

type XrayUDP struct {
	u    *xnative.UDP
	p    *Pool
	xr   *xrayConn
	once sync.Once
}

func (p *Pool) XrayUDP(onPacket func(src *net.UDPAddr, data []byte)) (*XrayUDP, error) {
	x := p.xrayClient()
	if x == nil {
		return nil, ErrNoSession
	}
	u := &XrayUDP{p: p, xr: x}
	u.u = x.c.UDP(func(src *net.UDPAddr, d []byte) {
		p.RX.Add(int64(len(d)))
		onPacket(src, d)
	})
	if !x.track(u, u.Close) {
		u.u.Close()
		return nil, ErrNoSession
	}
	return u, nil
}

func (u *XrayUDP) Send(dst *net.UDPAddr, data []byte) error {
	u.p.TX.Add(int64(len(data)))
	return u.u.Send(dst, data)
}

func (u *XrayUDP) Close() {
	u.once.Do(func() {
		u.xr.untrack(u)
		u.u.Close()
	})
}
func (p *Pool) slowDNSForward(ctx context.Context) (int, error) {
	pr := p.P
	if _, err := p.dialer.slowDNS(ctx); err != nil {
		return 0, fmt.Errorf("SlowDNS (NS %s): %v", pr.DNSDomain, err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		ln.Close()
		return 0, ErrNoSession
	}
	p.dnsLn = ln
	p.mu.Unlock()
	port := ln.Addr().(*net.TCPAddr).Port
	p.Log.Infof("dns", "SlowDNS ready (NS %s), Xray goes through it", pr.DNSDomain)
	go netx.Serve(ln, p.dnsRelay)
	return port, nil
}

func (p *Pool) dnsRelay(c net.Conn) {
	st, _, err := p.dialer.Dial(p.ctx)
	if err != nil {
		c.Close()
		p.Log.Debugf("dns", "SlowDNS stream: %v", err)
		return
	}
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(st, c)
	go cp(c, st)
	select {
	case <-done:

		select {
		case <-done:
		case <-time.After(5 * time.Second):
		case <-p.dead:
		}
	case <-p.dead:
	}
	c.Close()
	st.Close()
}
