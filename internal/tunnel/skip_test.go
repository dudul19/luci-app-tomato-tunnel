package tunnel

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/logx"
)

func gluedProxy(t *testing.T, sshAddr, body string, silent bool) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				time.Sleep(150 * time.Millisecond)
				var req []byte
				buf := make([]byte, 4096)
				for !bytes.Contains(req, []byte("\r\n\r\n")) {
					c.SetReadDeadline(time.Now().Add(5 * time.Second))
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					req = append(req, buf[:n]...)
				}
				c.SetReadDeadline(time.Time{})
				up, err := net.Dial("tcp", sshAddr)
				if err != nil {
					return
				}
				defer up.Close()
				if !silent {
					c.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n\r\n" + body))
				}
				go io.Copy(c, up)
				io.Copy(up, c)
			}()
		}
	}()
	return ln.Addr().String()
}

func connectVia(t *testing.T, front string) time.Duration {
	t.Helper()
	echo := echoServer(t)
	h, port := hp(front)
	p := config.Profile{Name: "t", UsePayload: true, Host: h, Port: port, User: "dudul", Pass: "secret",
		Bug: "bug.example.com", UA: "ua"}
	pool := NewPool(p, "auto", "", logx.New("", 50, false))
	t0 := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := pool.Connect(ctx, 1); err != nil {
		t.Fatal(err)
	}
	took := time.Since(t0)
	defer pool.Close()
	roundTrip(t, pool, echo)
	return took
}

func TestClientWaitsForProxyReply(t *testing.T) {
	sshAddr := oldSSHServer(t, true)
	for i := 0; i < 5; i++ {
		connectVia(t, gluedProxy(t, sshAddr, "", false))
	}
}

func TestBannerGluedToReplyBody(t *testing.T) {
	sshAddr := oldSSHServer(t, false)
	connectVia(t, gluedProxy(t, sshAddr, "<b>Welcome</b>", false))
}

func TestSilentProxyStillConnects(t *testing.T) {
	old := replyWait
	replyWait = 300 * time.Millisecond
	defer func() { replyWait = old }()
	sshAddr := oldSSHServer(t, false)
	if took := connectVia(t, gluedProxy(t, sshAddr, "", true)); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestBannerHelper(t *testing.T) {
	for in, want := range map[string]int{
		"SSH-2.0-dropbear\r\n":    0,
		"okSSH-2.0-dropbear\r\n":  2,
		"xxSSH-1.99-OpenSSH\r\n":  2,
		"HTTP/1.1 200 OK\r\n\r\n": -1,
	} {
		if got := banner([]byte(in)); got != want {
			t.Errorf("banner(%q) = %d, want %d", strings.TrimSpace(in), got, want)
		}
	}
}
