package xnative

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const tUUID = "79b42a47-e3e1-4d47-9bf6-a5730199c27c"

type tcase struct {
	proto, net, mode string
	tls              bool
	port             int
}

func certFiles(t *testing.T, dir string) (string, string) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test.local"}, DNSNames: []string{"test.local"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	kb, _ := x509.MarshalECPrivateKey(k)
	cf, kf := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	os.WriteFile(cf, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600)
	os.WriteFile(kf, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0600)
	return cf, kf
}

func inbound(c tcase, cf, kf string) map[string]any {
	var settings map[string]any
	switch c.proto {
	case "vless":
		settings = map[string]any{"clients": []any{map[string]any{"id": tUUID}}, "decryption": "none"}
	case "vmess":
		settings = map[string]any{"clients": []any{map[string]any{"id": tUUID}}}
	default:
		settings = map[string]any{"clients": []any{map[string]any{"password": tUUID}}}
	}
	ss := map[string]any{"network": c.net}
	switch c.net {
	case "ws":
		ss["wsSettings"] = map[string]any{"path": "/wsp"}
	case "httpupgrade":
		ss["httpupgradeSettings"] = map[string]any{"path": "/hup"}
	case "grpc":
		ss["grpcSettings"] = map[string]any{"serviceName": "svc"}
	case "xhttp":
		ss["xhttpSettings"] = map[string]any{"path": "/xh", "mode": "auto"}
	}
	if c.tls {
		ss["security"] = "tls"
		alpn := []string{"http/1.1"}
		if c.net == "grpc" || (c.net == "xhttp" && c.mode == "stream-one") {
			alpn = []string{"h2"}
		}
		if c.net == "xhttp" {
			alpn = []string{"h2", "http/1.1"}
		}
		ss["tlsSettings"] = map[string]any{"alpn": alpn, "certificates": []any{map[string]any{"certificateFile": cf, "keyFile": kf}}}
	}
	return map[string]any{"listen": "127.0.0.1", "port": c.port, "protocol": c.proto, "settings": settings, "streamSettings": ss}
}

func TestE2E(t *testing.T) {
	bin := os.Getenv("TT_XRAY_FULL")
	if bin == "" {
		t.Skip("set TT_XRAY_FULL to an xray binary")
	}
	dir := t.TempDir()
	cf, kf := certFiles(t, dir)
	var cases []tcase
	port := 21400
	for _, p := range []string{"vless", "vmess", "trojan"} {
		for _, n := range []string{"tcp", "ws", "httpupgrade", "grpc", "xhttp:packet-up", "xhttp:stream-one"} {
			for _, tl := range []bool{false, true} {
				nn, mode, _ := strings.Cut(n, ":")
				cases = append(cases, tcase{p, nn, mode, tl, port})
				port++
			}
		}
	}
	var ins []any
	for _, c := range cases {
		ins = append(ins, inbound(c, cf, kf))
	}
	cfg, _ := json.Marshal(map[string]any{"log": map[string]any{"loglevel": "warning"}, "inbounds": ins,
		"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow"}}}}}})
	os.WriteFile(filepath.Join(dir, "s.json"), cfg, 0600)
	srv := exec.Command(bin, "run", "-c", filepath.Join(dir, "s.json"))
	srv.Stdout, srv.Stderr = os.Stderr, os.Stderr
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Process.Kill()
	time.Sleep(1500 * time.Millisecond)

	big := strings.Repeat("0123456789abcdef", 64*1024)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			io.Copy(w, r.Body)
			return
		}
		io.WriteString(w, big)
	}))
	defer web.Close()
	uc, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer uc.Close()
	go func() {
		b := make([]byte, 65535)
		for {
			n, a, err := uc.ReadFromUDP(b)
			if err != nil {
				return
			}
			uc.WriteToUDP(b[:n], a)
		}
	}()

	for _, c := range cases {
		name := fmt.Sprintf("%s-%s-%s-tls%v", c.proto, c.net, c.mode, c.tls)
		t.Run(name, func(t *testing.T) {
			port := c.port
			cl, err := New(Config{Proto: c.proto, ID: tUUID, Net: c.net, Mode: c.mode, Path: map[string]string{"ws": "/wsp?ed=2048", "httpupgrade": "/hup", "xhttp": "/xh"}[c.net],
				Service: "svc", Host: "test.local", TLS: c.tls, SNI: "test.local", Insecure: true,
				Dial: func(ctx context.Context) (net.Conn, error) {
					var d net.Dialer
					return d.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
				}})
			if err != nil {
				t.Fatal(err)
			}
			defer cl.Close()
			hc := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, a string) (net.Conn, error) { return cl.DialTCP(ctx, a) }}}
			for i := 0; i < 2; i++ {
				r, err := hc.Get(web.URL)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := io.ReadAll(r.Body)
				r.Body.Close()
				if string(b) != big {
					t.Fatalf("GET body mismatch %d", len(b))
				}
				r, err = hc.Post(web.URL, "x", strings.NewReader(big[:300000]))
				if err != nil {
					t.Fatal(err)
				}
				b, _ = io.ReadAll(r.Body)
				r.Body.Close()
				if string(b) != big[:300000] {
					t.Fatalf("POST echo mismatch %d", len(b))
				}
				hc.CloseIdleConnections()
			}
			got := make(chan string, 4)
			u := cl.UDP(func(src *net.UDPAddr, d []byte) { got <- string(d) })
			defer u.Close()
			dst := uc.LocalAddr().(*net.UDPAddr)
			for _, m := range []string{"ping-1", strings.Repeat("u", 1400)} {
				if err := u.Send(dst, []byte(m)); err != nil {
					t.Fatal(err)
				}
				select {
				case g := <-got:
					if g != m {
						t.Fatalf("udp mismatch")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("udp timeout")
				}
			}
		})
	}
}
