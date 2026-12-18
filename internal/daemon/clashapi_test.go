package daemon

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/logx"
)

func apiDaemon(t *testing.T) (*Daemon, *httptest.Server) {
	d := &Daemon{log: logx.New("", 50, false)}
	cfg := &config.Config{}
	cfg.Main.CheckURL = "http://cp.cloudflare.com/generate_204"
	cfg.Main.Policy = "fallback"
	cfg.Profiles = []config.Profile{{ID: "a1", Name: "Atha", Type: "xray", XProto: "trojan"}, {ID: "b2", Name: "Belajar", Type: "ssh"}, {ID: "c3", Name: "Atha"}}
	d.cfgp.Store(cfg)
	d.st = Status{State: "connected", Profile: "a1", PingMS: 120, RateRX: 1000, RateTX: 50, Updated: time.Now().Unix()}
	f := d.flows.add("tcp", "1.2.3.4:443", "Atha")
	f.rx.Add(500)
	d.log.Infof("connect", "hello log")
	a := &clashAPI{d: d, secret: "s3"}
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	return d, srv
}

func get(t *testing.T, u string, v any) int {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Authorization", "Bearer s3")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if v != nil {
		json.NewDecoder(r.Body).Decode(v)
	}
	return r.StatusCode
}

func TestClashAPI(t *testing.T) {
	d, srv := apiDaemon(t)
	if r, _ := http.Get(srv.URL + "/proxies"); r.StatusCode != 401 {
		t.Fatal("no auth must be 401")
	}
	var px struct{ Proxies map[string]map[string]any }
	get(t, srv.URL+"/proxies", &px)
	g := px.Proxies["Tomato"]
	if g["type"] != "Fallback" || g["now"] != "Atha" || len(g["all"].([]any)) != 3 {
		t.Fatalf("group %v", g)
	}
	if px.Proxies["Atha (c3)"] == nil || px.Proxies["Atha"]["type"] != "Trojan" {
		t.Fatalf("proxies %v", px.Proxies)
	}
	if m := px.Proxies["Mode"]; m["now"] != "Fallback" || len(m["all"].([]any)) != 4 {
		t.Fatalf("mode group %v", m)
	}
	var cs map[string]any
	get(t, srv.URL+"/connections", &cs)
	if n := len(cs["connections"].([]any)); n != 1 {
		t.Fatalf("conns %v", cs)
	}
	var rs map[string]any
	if get(t, srv.URL+"/rules", &rs) != 200 {
		t.Fatal("rules")
	}
	c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	io.WriteString(c, "GET /logs?token=s3&level=info HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
	br := bufio.NewReader(c)
	l, _ := br.ReadString('\n')
	if !strings.Contains(l, "101") {
		t.Fatal(l)
	}
	for {
		l, _ = br.ReadString('\n')
		if l == "\r\n" {
			break
		}
	}
	h := make([]byte, 2)
	io.ReadFull(br, h)
	p := make([]byte, h[1]&127)
	io.ReadFull(br, p)
	if !strings.Contains(string(p), "hello log") {
		t.Fatalf("first log frame %q", p)
	}
	d.log.Warnf("xray", "live line")
	io.ReadFull(br, h)
	p = make([]byte, h[1]&127)
	io.ReadFull(br, p)
	if !strings.Contains(string(p), `"warning"`) || !strings.Contains(string(p), "live line") {
		t.Fatalf("live log frame %q", p)
	}
}

func TestClashUI(t *testing.T) {
	_, srv := apiDaemon(t)
	old := ZashDir
	ZashDir = t.TempDir()
	defer func() { ZashDir = old }()
	os.MkdirAll(ZashDir+"/assets", 0755)
	os.WriteFile(ZashDir+"/index.html", []byte("<html>z</html>"), 0644)
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write([]byte("console.log(1)"))
	zw.Close()
	os.WriteFile(ZashDir+"/assets/a.js.gz", b.Bytes(), 0644)
	r, err := http.Get(srv.URL + "/ui/assets/a.js")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(body) != "console.log(1)" || !strings.Contains(r.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("gz asset %q %v", body, r.Header)
	}
	r, _ = http.Get(srv.URL + "/ui/?hostname=x")
	body, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if string(body) != "<html>z</html>" {
		t.Fatalf("index %q", body)
	}
	r, _ = http.Get(srv.URL + "/ui/../../etc/passwd")
	body, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if strings.Contains(string(body), "root:") {
		t.Fatal("path escape")
	}
}
