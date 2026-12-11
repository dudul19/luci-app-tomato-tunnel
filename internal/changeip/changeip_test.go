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
		case "/api/net/plmn-list":
			if r.Header.Get("Cookie") != "SessionID=logged" {
				io.WriteString(w, "<error><code>125002</code></error>")
				return
			}
			sw = append(sw, r.Method)
			io.WriteString(w, "<response><Networks></Networks></response>")
		}
	}))
	defer srv.Close()
	h := &Hilink{Addr: srv.URL, User: "admin", Pass: "secret"}
	if err := h.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sw) != 1 || sw[0] != "GET" {
		t.Fatalf("scan calls %v", sw)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/webserver/SesTokInfo":
			io.WriteString(w, "<response><SesInfo>SessionID=x</SesInfo><TokInfo>t</TokInfo></response>")
		case "/api/user/state-login":
			io.WriteString(w, "<response><State>0</State></response>")
		case "/api/net/plmn-list":
			io.WriteString(w, "<error><code>100002</code></error>")
		}
	}))
	defer bad.Close()
	if err := (&Hilink{Addr: bad.URL}).Scan(context.Background()); err == nil || !strings.Contains(err.Error(), "100002") {
		t.Fatalf("scan error %v", err)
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

func TestParseADBCell(t *testing.T) {
	out := "    Current upstream: ccmni3\n" +
		"1: lo    inet 127.0.0.1/8 scope host lo\\       valid_lft forever\n" +
		"14: ccmni0    inet 154.136.91.210/16 scope global ccmni0\\       valid_lft forever\n" +
		"17: ccmni3    inet 10.54.250.67/8 scope global ccmni3\\       valid_lft forever\n" +
		"48: rndis0    inet 10.112.193.52/24 brd 10.112.193.255 scope global rndis0\\       valid_lft forever\n"
	if got := parseADBCell(out); got != "10.54.250.67" {
		t.Fatalf("got %q", got)
	}
	if got := parseADBCell(strings.Replace(out, "ccmni3\n", "null\n", 1)); got != "" {
		t.Fatalf("no upstream: got %q", got)
	}
	if got := parseADBCell("14: ccmni0    inet 154.136.91.210/16 scope global ccmni0\n"); got != "" {
		t.Fatalf("no tethering line: got %q", got)
	}
}

func TestADBWaitsForCellData(t *testing.T) {
	defer func(f func(context.Context, string) string) { pubIP = f }(pubIP)
	defer func(f func(context.Context, string) string) { adbOut = f }(adbOut)
	pubIP = func(context.Context, string) string { return "" }
	n := 0
	adbOut = func(context.Context, string) string {
		n++
		switch {
		case n < 3:
			return "Current upstream: null\n"
		case n < 5:
			return "Current upstream: ccmni3\n17: ccmni3    inet 10.54.250.67/8 scope global ccmni3\n"
		}
		return "Current upstream: ccmni4\n18: ccmni4    inet 10.61.2.9/8 scope global ccmni4\n"
	}
	old := addrs{local: "10.54.250.67"}
	got := waitNew(context.Background(), "usb0", func() string { return adbCellIP(context.Background(), "") }, old, 30*time.Second)
	if got.local != "10.61.2.9" {
		t.Fatalf("got %+v", got)
	}
}
