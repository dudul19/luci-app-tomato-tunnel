package rules

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in  string
		ok  bool
		out string
	}{
		{"DOMAIN-SUFFIX,KlikBCA.com,DIRECT", true, "DOMAIN-SUFFIX,klikbca.com,Direct"},
		{"domain-keyword,ads,reject", true, "DOMAIN-KEYWORD,ads,Block"},
		{"IP-CIDR,10.1.2.3/8,Direct,no-resolve", true, "IP-CIDR,10.0.0.0/8,Direct"},
		{"IP-CIDR,1.2.3.4,Block", true, "IP-CIDR,1.2.3.4/32,Block"},
		{"GEOIP,id,Direct", true, "GEOIP,ID,Direct"},
		{"GEOIP,US,Direct", false, ""},
		{"DST-PORT,8000-8100,Tunnel", true, "DST-PORT,8000-8100,Tunnel"},
		{"PROCESS-NAME,chrome.exe,Proxy", false, ""},
		{"DOMAIN-SUFFIX,x.com,🚀 Proxy", true, "DOMAIN-SUFFIX,x.com,🚀 Proxy"},
		{"DOMAIN-SUFFIX,x.com,", false, ""},
		{"DOMAIN,x", false, ""},
	} {
		r, err := Parse(c.in)
		if (err == nil) != c.ok {
			t.Fatalf("%s: err %v", c.in, err)
		}
		if c.ok && r.String() != c.out {
			t.Fatalf("%s: got %s", c.in, r.String())
		}
	}
}

func TestGroups(t *testing.T) {
	e := New(Config{Enabled: true, Default: Group, DefGroup: "Lainnya", Groups: map[string]bool{"Bank": true, "Lainnya": true},
		Rules: []string{"DOMAIN-SUFFIX,bca.co.id,Bank", "DOMAIN-SUFFIX,x.com,Hilang", "DST-PORT,53,Direct"}})
	if len(e.Skipped) != 1 {
		t.Fatalf("skipped %v", e.Skipped)
	}
	if a, i := e.Match(Query{Name: "ib.bca.co.id", Port: 443}); a != Group || e.Target(i) != "Bank" {
		t.Fatalf("bank: %v %q", a, e.Target(i))
	}
	if a, i := e.Match(Query{Name: "x.com", Port: 443}); a != Group || i != -1 || e.Target(i) != "Lainnya" {
		t.Fatalf("default: %v %d %q", a, i, e.Target(i))
	}
	if a, _ := e.Match(Query{Name: "dns.test", Port: 53}); a != Direct {
		t.Fatalf("direct: %v", a)
	}
	if e.DefaultName() != "Lainnya" || e.Rules()[0].String() != "DOMAIN-SUFFIX,bca.co.id,Bank" {
		t.Fatalf("names: %s %s", e.DefaultName(), e.Rules()[0].String())
	}
	e = New(Config{Enabled: true, Default: Group, DefGroup: "Hilang"})
	if e.Default() != Tunnel || len(e.Skipped) != 1 {
		t.Fatalf("missing default group: %v %v", e.Default(), e.Skipped)
	}
}

func TestMatchOrder(t *testing.T) {
	dir := t.TempDir()
	es, _, err := ParseList([]byte("payload:\n  - '+.ads.example'\n  - 'DOMAIN,full.example'\n  - IP-CIDR,9.9.9.0/24\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := saveList(ListPath(dir, "s1"), es); err != nil {
		t.Fatal(err)
	}
	geo := filepath.Join(dir, "id.txt")
	os.WriteFile(geo, []byte("36.64.0.0/11\n36.64.0.0/12\n103.0.0.0/22\n"), 0644)
	e := New(Config{Enabled: true, Default: Tunnel, BlockDNS: true, Dir: dir, GeoIDFile: geo, Sets: map[string]string{"s1": "Ads"},
		Rules: []string{"DOMAIN-SUFFIX,ok.ads.example,Direct", "RULE-SET,s1,Block", "GEOIP,ID,Direct", "DST-PORT,53,Direct", "RULE-SET,nope,Block"}})
	if len(e.Skipped) != 1 {
		t.Fatalf("skipped %v", e.Skipped)
	}
	check := func(q Query, want Action, idx int) {
		t.Helper()
		a, i := e.Match(q)
		if a != want || i != idx {
			t.Fatalf("%+v: got %v #%d, want %v #%d", q, a, i, want, idx)
		}
	}
	check(Query{Name: "a.ok.ads.example"}, Direct, 0)
	check(Query{Name: "x.ads.example."}, Block, 1)
	check(Query{Name: "full.example"}, Block, 1)
	check(Query{Name: "sub.full.example"}, Tunnel, -1)
	check(Query{IP: netip.MustParseAddr("9.9.9.9")}, Block, 1)
	check(Query{IP: netip.MustParseAddr("36.80.1.1")}, Direct, 2)
	check(Query{IP: netip.MustParseAddr("::ffff:103.0.3.255")}, Direct, 2)
	check(Query{IP: netip.MustParseAddr("103.0.4.0")}, Tunnel, -1)
	check(Query{IP: netip.MustParseAddr("8.8.8.8"), Port: 53}, Direct, 3)
	if b, i := e.BlockName("tracker.ads.example"); !b || i != 1 {
		t.Fatal("dns block", b, i)
	}
	if b, _ := e.BlockName("a.ok.ads.example"); b {
		t.Fatal("direct rule above must win")
	}
	h := e.Hits()
	if h[1] != 4 || h[len(h)-1] != 2 {
		t.Fatalf("hits %v", h)
	}
}

func TestDisabledAndDefault(t *testing.T) {
	e := New(Config{Enabled: false, Default: Block, Rules: []string{"DOMAIN,a.b,Block"}})
	if e.On() {
		t.Fatal("disabled engine is on")
	}
	if a, _ := e.Match(Query{Name: "a.b"}); a != Tunnel {
		t.Fatal(a)
	}
	e = New(Config{Enabled: true, Default: Direct})
	if a, i := e.Match(Query{Name: "x.y"}); a != Direct || i != -1 {
		t.Fatal(a, i)
	}
}

func TestFormats(t *testing.T) {
	for name, c := range map[string]struct {
		body   string
		total  int
		format string
	}{
		"hosts":   {"# c\n0.0.0.0 ads.a.com\n127.0.0.1 localhost\n0.0.0.0 b.com # x\n", 2, "hosts"},
		"plain":   {"a.com\n.b.com\n+.c.com\nbad line here x\n", 3, "domain list"},
		"clash":   {"DOMAIN-SUFFIX,a.com\nDOMAIN-KEYWORD,ads\nIP-CIDR,1.1.1.0/24,no-resolve\nPROCESS-NAME,x\nDOMAIN-SUFFIX,lan\nDST-PORT,5000-5100\n", 5, "Clash list"},
		"adblock": {"! c\n||ads.x.com^\n||y.com^\n", 2, "adblock"},
		"ips":     {"1.2.3.0/24\n5.6.7.8\n2001:db8::/32\n", 3, "IP list"},
	} {
		_, st, err := ParseList([]byte(c.body))
		if err != nil || st.Total != c.total || st.Format != c.format {
			t.Fatalf("%s: %+v %v", name, st, err)
		}
	}
	if _, _, err := ParseList([]byte("# nothing\n")); err == nil {
		t.Fatal("empty list accepted")
	}
}

func TestListPorts(t *testing.T) {
	es, _, err := ParseList([]byte("payload:\n  - DOMAIN-SUFFIX,神奇宝贝.cn\n  - DST-PORT,3478\n  - DST-PORT,5000-5100\n  - DOMAIN-SUFFIX,local\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "x.list")
	saveList(p, es)
	l, _ := LoadList(p)
	for q, want := range map[Query]bool{{Port: 3478}: true, {Port: 5050}: true, {Port: 443}: false, {Name: "printer.local"}: true, {Name: "local.com"}: false, {Name: "www.xn--mts47c3w9b1qr.cn"}: true} {
		if l.Match(q) != want {
			t.Fatalf("%+v want %v", q, want)
		}
	}
}

func TestUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/404" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("0.0.0.0 a.com\n0.0.0.0 b.com\n"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	m, err := Update(context.Background(), srv.Client(), dir, "rs1", srv.URL+"/ok")
	if err != nil || m.Total != 2 || m.Updated == 0 {
		t.Fatal(m, err)
	}
	m, err = Update(context.Background(), srv.Client(), dir, "rs1", srv.URL+"/404")
	if err == nil || m.Error != "HTTP 404" || m.Total != 2 {
		t.Fatal(m, err)
	}
	l, err := LoadList(ListPath(dir, "rs1"))
	if err != nil || !l.HasName("x.a.com") {
		t.Fatal("old copy kept", err)
	}
}

func TestLocalList(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "ads.txt")
	os.WriteFile(src, []byte("0.0.0.0 ads.example.com\n0.0.0.0 track.example.net\n"), 0644)
	for _, u := range []string{src, "file://" + src} {
		m, err := Update(context.Background(), nil, dir, "rs_local", u)
		if err != nil || m.Total != 2 || m.Format != "hosts" {
			t.Fatalf("%s: %+v %v", u, m, err)
		}
	}
	if _, err := Update(context.Background(), nil, dir, "rs_x", filepath.Join(dir, "missing.txt")); err == nil {
		t.Fatal("missing file must fail")
	}
	if _, err := Fetch(context.Background(), nil, "ftp://x"); err == nil {
		t.Fatal("ftp accepted")
	}
}
