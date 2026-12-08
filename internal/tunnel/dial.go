package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/logx"
)

type Dialer struct {
	P       config.Profile
	Iface   string
	Log     *logx.Logger
	Raw     bool
	quiet   atomic.Bool
	mu      sync.Mutex
	dns     *SlowDNS
	dnsType uint16
}

func (d *Dialer) netDialer() *net.Dialer {
	nd := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if d.Iface != "" {
		iface := d.Iface
		nd.Control = func(network, address string, c syscall.RawConn) error {
			var serr error
			err := c.Control(func(fd uintptr) {
				serr = bindToDevice(int(fd), iface)
			})
			if err != nil {
				return err
			}
			return serr
		}
	}
	return nd
}

// Server addresses are kept per host name: a Pool, and so its Dialer, is
// rebuilt on every reconnect, and a reconnect must not wait on the operator's
// DNS (it used to stall 20-40 s there, or fail when the operator drops DNS
// while the tunnel is down). The cache is also written to HostCacheFile (RAM,
// /var/run) so a daemon restart starts with it.
var hostCache = struct {
	sync.Mutex
	loaded  bool
	ip      map[string]string
	pending map[string]bool
}{ip: map[string]string{}, pending: map[string]bool{}}

var HostCacheFile = envOr("TT_RUNDIR", "/var/run/tomato-tunnel") + "/hosts.json"

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// loadHosts reads the cache file once; the caller holds hostCache.
func loadHosts() {
	if hostCache.loaded {
		return
	}
	hostCache.loaded = true
	b, err := os.ReadFile(HostCacheFile)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for h, ip := range m {
		if net.ParseIP(ip) != nil && hostCache.ip[h] == "" {
			hostCache.ip[h] = ip
		}
	}
}

// saveHosts writes the cache file; the caller holds hostCache.
func saveHosts() {
	b, err := json.Marshal(hostCache.ip)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(HostCacheFile), 0o755) != nil {
		return
	}
	tmp := HostCacheFile + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, HostCacheFile)
	}
}

var (
	resolveWait = 8 * time.Second
	refreshWait = 20 * time.Second
)

var lookupAddrs = func(ctx context.Context, nd *net.Dialer, host string) ([]net.IP, error) {
	return UpstreamResolver(nd).LookupIP(ctx, "ip", host)
}

var nat64Prefix = net.ParseIP("64:ff9b::")

// pickAddr chooses the address to dial. IPv4 first. When the A query failed
// but an operator's DNS64 still answered AAAA, the answer is a NAT64 address
// (64:ff9b::/96) the router usually has no route to: the IPv4 address inside
// it is used instead. A plain IPv6 address only for a host without IPv4.
func pickAddr(ips []net.IP) string {
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	for _, ip := range ips {
		if ip16 := ip.To16(); ip16 != nil && net.IP(ip16[:12]).Equal(nat64Prefix[:12]) {
			return net.IP(ip16[12:16]).String()
		}
	}
	if len(ips) > 0 {
		return ips[0].String()
	}
	return ""
}

func isV4(ip string) bool { return strings.Contains(ip, ".") }

// storeHost never lets an IPv6 answer replace a known IPv4 address.
func storeHost(host, ip string) {
	hostCache.Lock()
	defer hostCache.Unlock()
	loadHosts()
	old := hostCache.ip[host]
	if old == ip || (old != "" && isV4(old) && !isV4(ip)) {
		return
	}
	hostCache.ip[host] = ip
	saveHosts()
}

func cachedHost(host string) string {
	hostCache.Lock()
	defer hostCache.Unlock()
	loadHosts()
	return hostCache.ip[host]
}

func (d *Dialer) lookup(ctx context.Context, host string) (string, error) {
	ips, err := lookupAddrs(ctx, d.netDialer(), host)
	ip := pickAddr(ips)
	if ip == "" {
		if err == nil {
			err = fmt.Errorf("no address for %s", host)
		}
		return "", err
	}
	storeHost(host, ip)
	return cachedHost(host), nil
}

// refresh looks the host up again in the background, one lookup per host at
// a time, so a changed server address is picked up by the next connect.
func (d *Dialer) refresh(host string) {
	hostCache.Lock()
	if hostCache.pending[host] {
		hostCache.Unlock()
		return
	}
	hostCache.pending[host] = true
	hostCache.Unlock()
	go func() {
		defer func() {
			hostCache.Lock()
			delete(hostCache.pending, host)
			hostCache.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), refreshWait)
		defer cancel()
		old := cachedHost(host)
		if ip, err := d.lookup(ctx, host); err == nil && ip != old && d.Log != nil {
			d.Log.Debugf("tcp", "%s now resolves to %s (was %s)", host, ip, old)
		}
	}()
}

func (d *Dialer) resolve(ctx context.Context, host string) (string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return host, nil
	}
	if ip := cachedHost(host); ip != "" {
		d.refresh(host)
		return ip, nil
	}
	lctx, cancel := context.WithTimeout(ctx, resolveWait)
	defer cancel()
	return d.lookup(lctx, host)
}

func UpstreamResolver(nd *net.Dialer) *net.Resolver {
	servers := upstreamServers()
	var i int
	var mu sync.Mutex
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			mu.Lock()
			s := servers[i%len(servers)]
			i++
			mu.Unlock()
			return nd.DialContext(ctx, network, net.JoinHostPort(s, "53"))
		},
	}
}

func upstreamServers() []string {
	var out []string
	for _, f := range []string{"/tmp/resolv.conf.d/resolv.conf.auto", "/tmp/resolv.conf.auto"} {
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 2 && fs[0] == "nameserver" {
				ip := net.ParseIP(fs[1])
				if ip != nil && !ip.IsLoopback() {
					out = append(out, fs[1])
				}
			}
		}
		fh.Close()
		if len(out) > 0 {
			break
		}
	}
	return append(out, "1.1.1.1", "8.8.8.8")
}

type Info struct {
	Target string
	Sent   []byte
	skip   *skipConn
}

func (d *Dialer) infof(cat, f string, a ...any) {
	if d.quiet.Load() {
		d.Log.Debugf(cat, f, a...)
	} else {
		d.Log.Infof(cat, f, a...)
	}
}

func (d *Dialer) Quiet() { d.quiet.Store(true) }

func (i *Info) Replies() []string {
	if i == nil || i.skip == nil {
		return nil
	}
	return i.skip.replies
}

func (d *Dialer) Dial(ctx context.Context) (net.Conn, *Info, error) {
	p := d.P
	key := p.ID + "\x00" + p.Name
	p.Host, p.Bug, p.Proxy = PickValue(p.Host, key+"h"), PickValue(p.Bug, key+"b"), PickValue(p.Proxy, key+"p")
	serverIP := ""
	var c net.Conn
	info := &Info{}

	if p.UseDNS {
		s, err := d.slowDNS(ctx)
		if err != nil {
			return nil, nil, err
		}
		st, err := s.Open()
		if err != nil {
			d.mu.Lock()
			if d.dns == s {
				d.dns = nil
			}
			d.mu.Unlock()
			s.Close()
			return nil, nil, err
		}
		c = st
		info.Target = "slowdns " + p.DNSDomain
		if s.FirstStream() {
			d.Log.Infof("dns", "SlowDNS stream opened (NS %s)", p.DNSDomain)
		} else {
			d.Log.Debugf("dns", "SlowDNS stream opened (NS %s)", p.DNSDomain)
		}
	} else {
		host, port := p.Host, p.Port
		if p.Proxy != "" {
			h, ps, _ := net.SplitHostPort(p.Proxy)
			pp, _ := strconv.Atoi(ps)
			host, port = h, pp
		}
		ip, err := d.resolve(ctx, host)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve %s: %v", host, err)
		}
		if p.Proxy == "" {
			serverIP = ip
		}
		info.Target = net.JoinHostPort(host, strconv.Itoa(port))
		d.infof("tcp", "Connecting to %s", info.Target)
		t0 := time.Now()
		raw, err := d.netDialer().DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			return nil, nil, fmt.Errorf("TCP %s (%s): %v", info.Target, ip, err)
		}
		d.infof("tcp", "Connected to %s (%s) in %d ms", host, ip, time.Since(t0).Milliseconds())
		if tc, ok := raw.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		c = raw
	}

	if p.UseTLS {
		sni := p.TLSName
		if sni == "" {
			sni = p.Bug
		}
		if sni == "" {
			sni = p.Host
		}
		t0 := time.Now()
		tc := tls.Client(c, &tls.Config{ServerName: sni, InsecureSkipVerify: p.Insecure, NextProtos: []string{"http/1.1"}})
		hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := tc.HandshakeContext(hctx)
		cancel()
		if err != nil {
			c.Close()
			if !p.Insecure && strings.Contains(err.Error(), "certificate") {
				return nil, nil, fmt.Errorf("TLS (SNI %s): %v — enable Allow insecure for bug hosts", sni, err)
			}
			return nil, nil, fmt.Errorf("TLS handshake (SNI %s): %v", sni, err)
		}
		d.infof("tls", "TLS handshake OK, SNI %s (%s, %d ms)", sni, tls.VersionName(tc.ConnectionState().Version), time.Since(t0).Milliseconds())
		c = tc
	}

	if !p.UsePayload {
		return c, info, nil
	}
	payload := p.Payload
	if strings.TrimSpace(payload) == "" {
		if p.UseTLS {
			payload = DefaultWSS
		} else {
			payload = DefaultWS
		}
	}
	if serverIP == "" && strings.Contains(strings.ToLower(payload), "[ip") {
		if ip, err := d.resolve(ctx, p.Host); err == nil {
			serverIP = ip
		}
	}
	segs := Build(payload, PayloadVars{Host: p.Host, Port: p.Port, Bug: p.Bug, UA: p.UA, IP: serverIP, Proxy: p.Proxy, Key: key},
		time.Duration(p.SplitDelay)*time.Millisecond)
	for i, s := range segs {
		if s.Delay > 0 {
			select {
			case <-time.After(s.Delay):
			case <-ctx.Done():
				c.Close()
				return nil, nil, ctx.Err()
			}
		}
		c.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if _, err := c.Write(s.Data); err != nil {
			c.Close()
			return nil, nil, fmt.Errorf("send payload: %v", err)
		}
		d.Log.Debugf("payload", "Payload part %d/%d sent (%d bytes)", i+1, len(segs), len(s.Data))
	}
	c.SetWriteDeadline(time.Time{})
	total := 0
	for _, s := range segs {
		total += len(s.Data)
		info.Sent = append(info.Sent, s.Data...)
	}
	if len(segs) > 1 {
		d.infof("payload", "Payload sent in %d parts (%d bytes)", len(segs), total)
	} else {
		d.infof("payload", "Payload sent (%d bytes)", total)
	}
	if d.Raw {
		return c, info, nil
	}

	sk := newSkipConn(c, p.Enhanced)
	sk.log = d.Log
	info.skip = sk
	return sk, info, nil
}

func (d *Dialer) slowDNS(ctx context.Context) (*SlowDNS, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dns != nil && !d.dns.Closed() {
		return d.dns, nil
	}
	s, err := NewSlowDNS(ctx, d.P.DNSDomain, d.P.DNSPubkey, d.effectiveResolver(), d.P.DNSType, d.dnsType, SlowDNSTune{EDNS: d.P.DNSEdns, Window: d.P.DNSWindow, Polls: d.P.DNSPolls, Sockets: d.P.DNSSockets, RTOMax: d.P.DNSRTOMax, NoEarly: !d.P.DNSEarly}, d.netDialer(), d.Log)
	if err != nil {
		return nil, err
	}
	d.dns = s
	d.dnsType = s.QType
	return s, nil
}

func (d *Dialer) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dns != nil {
		d.dns.Close()
		d.dns = nil
	}
}
