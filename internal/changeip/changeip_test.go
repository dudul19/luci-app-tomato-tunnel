package changeip

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHilink(t *testing.T) {
	var sw []string
	logged := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/webserver/SesTokInfo":
			io.WriteString(w, "<response><SesInfo>SessionID=abc</SesInfo><TokInfo>tok123</TokInfo></response>")
		case "/api/user/state-login":
			st := "-1"
			if logged {
				st = "0"
			}
			io.WriteString(w, "<response><State>"+st+"</State><password_type>4</password_type></response>")
		case "/api/user/login":
			b, _ := io.ReadAll(r.Body)
			want := "<Password>"
			if r.Header.Get("__RequestVerificationToken") != "tok123" || !strings.Contains(string(b), want) {
				io.WriteString(w, "<error><code>108006</code></error>")
				return
			}
			logged = true
			http.SetCookie(w, &http.Cookie{Name: "SessionID", Value: "logged"})
			io.WriteString(w, "<response>OK</response>")
		case "/api/dialup/mobile-dataswitch":
			if r.Header.Get("Cookie") != "SessionID=logged" {
				io.WriteString(w, "<error><code>125002</code></error>")
				return
			}
			b, _ := io.ReadAll(r.Body)
			sw = append(sw, string(b))
			io.WriteString(w, "<response>OK</response>")
		}
	}))
	defer srv.Close()
	h := &Hilink{Addr: srv.URL, User: "admin", Pass: "secret"}
	if err := h.DataSwitch(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if err := h.DataSwitch(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(sw) != 2 || !strings.Contains(sw[0], ">0<") || !strings.Contains(sw[1], ">1<") {
		t.Fatalf("switch calls %v", sw)
	}
	if !matchPrefix("114.12.3.4", []string{"10.", "114.12."}) || matchPrefix("114.10.1.1", []string{"114.12."}) {
		t.Fatal("prefix")
	}
	for _, c := range []struct {
		ip   string
		pre  string
		want bool
	}{
		{"114.13.9.9", "114.12.0.0/14", true},
		{"114.16.0.1", "114.12.0.0/14", false},
		{"114.12.200.1", "114.12.5.6/16", true},
		{"36.80.1.1", "10.0.0.0/8", false},
		{"112.215.100.7", "112.215.0.0-112.215.127.255", true},
		{"112.215.128.0", "112.215.0.0-112.215.127.255", false},
		{"112.215.0.0", "112.215.0.0 - 112.215.0.0", true},
		{"114.1.2.3", "114.1.", true},
		{"114.10.2.3", "114.1.", false},
		{"114.12.0.1", "bad/99", false},
		{"2001:db8::1", "2001:db8::/32", true},
		{"2001:db8::1", "0.0.0.0-255.255.255.255", false},
		{"10.0.0.1", "10.0-10.19", true},
		{"10.19.255.255", "10.0-10.19", true},
		{"10.20.0.0", "10.0-10.19", false},
		{"10.145.3.3", "10.130 - 10.159", true},
		{"10.160.0.1", "10.130-10.159", false},
		{"10.5.1.1", "10.5.-10.6.", true},
		{"10.1.1.1", "10.x-10.9", false},
		{"", "10.0-10.19", false},
	} {
		if got := matchPrefix(c.ip, []string{c.pre}); got != c.want {
			t.Errorf("matchPrefix(%s, %s) = %v", c.ip, c.pre, got)
		}
	}
}

func TestHilinkWanIP(t *testing.T) {
	st := "901"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/webserver/SesTokInfo":
			io.WriteString(w, "<response><SesInfo>SessionID=abc</SesInfo><TokInfo>tok</TokInfo></response>")
		case "/api/user/state-login":
			io.WriteString(w, "<response><State>0</State></response>")
		case "/api/monitoring/status":
			io.WriteString(w, "<response><ConnectionStatus>"+st+"</ConnectionStatus><WanIPAddress>10.21.7.9</WanIPAddress></response>")
		}
	}))
	defer srv.Close()
	h := &Hilink{Addr: srv.URL}
	if ip := h.WanIP(context.Background()); ip != "10.21.7.9" {
		t.Fatalf("connected: got %q", ip)
	}
	st = "902"
	if ip := h.WanIP(context.Background()); ip != "" {
		t.Fatalf("disconnected: got %q", ip)
	}
}

func TestWaitNewNeedsPublicIP(t *testing.T) {
	defer func(f func(context.Context, string) string) { pubIP = f }(pubIP)
	n := 0
	pubIP = func(context.Context, string) string {
		n++
		if n < 3 {
			return "" // link still coming up
		}
		return "182.6.1.2"
	}
	local := func() string { return "192.168.8.100" }
	old := addrs{pub: "182.6.9.9", local: "192.168.8.100"}
	got := waitNew(context.Background(), "", local, old, 20*time.Second)
	if got.pub != "182.6.1.2" {
		t.Fatalf("returned before the public IP was back: %+v", got)
	}
}
