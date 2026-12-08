package tunnel

import (
	"context"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestPickAddr(t *testing.T) {
	ip := func(s ...string) (out []net.IP) {
		for _, x := range s {
			out = append(out, net.ParseIP(x))
		}
		return
	}
	cases := []struct {
		in   []net.IP
		want string
	}{
		{ip("2001:db8::1", "139.190.99.212"), "139.190.99.212"},
		{ip("64:ff9b::8bbe:63d4"), "139.190.99.212"},
		{ip("2001:db8::1"), "2001:db8::1"},
		{nil, ""},
	}
	for _, c := range cases {
		if got := pickAddr(c.in); got != c.want {
			t.Errorf("pickAddr(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func withLookup(t *testing.T, f func(ctx context.Context, nd *net.Dialer, host string) ([]net.IP, error)) {
	old := lookupAddrs
	lookupAddrs = f
	resetHosts(t, t.TempDir()+"/hosts.json")
	t.Cleanup(func() {
		for i := 0; i < 200; i++ { // let background refreshes finish
			hostCache.Lock()
			n := len(hostCache.pending)
			hostCache.Unlock()
			if n == 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		lookupAddrs = old
	})
}

func TestResolveUsesCacheWithoutWaiting(t *testing.T) {
	var calls atomic.Int32
	slow := make(chan struct{})
	withLookup(t, func(ctx context.Context, _ *net.Dialer, _ string) ([]net.IP, error) {
		if calls.Add(1) == 1 {
			return []net.IP{net.ParseIP("1.2.3.4")}, nil
		}
		select { // operator DNS hanging
		case <-slow:
		case <-ctx.Done():
		}
		return nil, errors.New("timeout")
	})
	defer close(slow)
	d := &Dialer{}
	if ip, err := d.resolve(context.Background(), "vip.example"); err != nil || ip != "1.2.3.4" {
		t.Fatalf("first resolve = %q, %v", ip, err)
	}
	// A new Dialer, as after a reconnect: the cached address comes back at once.
	t0 := time.Now()
	ip, err := (&Dialer{}).resolve(context.Background(), "vip.example")
	if err != nil || ip != "1.2.3.4" || time.Since(t0) > 100*time.Millisecond {
		t.Fatalf("cached resolve = %q, %v in %v", ip, err, time.Since(t0))
	}
}

func TestIPv6NeverReplacesIPv4(t *testing.T) {
	withLookup(t, func(context.Context, *net.Dialer, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("2001:db8::1")}, nil
	})
	storeHost("vip.example", "1.2.3.4")
	if ip, _ := (&Dialer{}).lookup(context.Background(), "vip.example"); ip != "1.2.3.4" {
		t.Fatalf("lookup = %q, want the IPv4 address kept", ip)
	}
}

func TestResolveFirstLookupIsBounded(t *testing.T) {
	withLookup(t, func(ctx context.Context, _ *net.Dialer, _ string) ([]net.IP, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	old := resolveWait
	resolveWait = 300 * time.Millisecond
	t.Cleanup(func() { resolveWait = old })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t0 := time.Now()
	if _, err := (&Dialer{}).resolve(ctx, "down.example"); err == nil {
		t.Fatal("want an error")
	}
	if el := time.Since(t0); el > resolveWait+time.Second {
		t.Fatalf("first lookup took %v", el)
	}
}

func resetHosts(t *testing.T, file string) {
	oldFile := HostCacheFile
	HostCacheFile = file
	hostCache.Lock()
	hostCache.loaded = false
	hostCache.ip = map[string]string{}
	hostCache.pending = map[string]bool{}
	hostCache.Unlock()
	t.Cleanup(func() { HostCacheFile = oldFile })
}

func TestHostCacheSurvivesRestart(t *testing.T) {
	withLookup(t, func(context.Context, *net.Dialer, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("139.190.99.212")}, nil
	})
	file := HostCacheFile
	if ip, err := (&Dialer{}).resolve(context.Background(), "vip.example"); err != nil || ip != "139.190.99.212" {
		t.Fatalf("resolve = %q, %v", ip, err)
	}
	// Daemon restart: memory empty, operator DNS dead.
	resetHosts(t, file)
	lookupAddrs = func(ctx context.Context, _ *net.Dialer, _ string) ([]net.IP, error) {
		return nil, errors.New("i/o timeout")
	}
	if ip, err := (&Dialer{}).resolve(context.Background(), "vip.example"); err != nil || ip != "139.190.99.212" {
		t.Fatalf("after restart resolve = %q, %v", ip, err)
	}
}

func TestHostCacheBadFileIgnored(t *testing.T) {
	withLookup(t, func(context.Context, *net.Dialer, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("1.2.3.4")}, nil
	})
	if err := os.WriteFile(HostCacheFile, []byte(`{"a":"not-an-ip","b":`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ip, err := (&Dialer{}).resolve(context.Background(), "a"); err != nil || ip != "1.2.3.4" {
		t.Fatalf("resolve = %q, %v", ip, err)
	}
}
