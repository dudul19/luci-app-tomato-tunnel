package daemon

import (
	"errors"
	"net"
	"testing"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/logx"
	"github.com/dudul19/tomato-tunnel/internal/proxy"
	"github.com/dudul19/tomato-tunnel/internal/rules"
	"golang.org/x/net/dns/dnsmessage"
)

func rulesDaemon(t *testing.T, m config.Main) *Daemon {
	d := &Daemon{log: logx.New(t.TempDir()+"/log", 100, false)}
	c := &config.Config{Main: m}
	d.cfgp.Store(c)
	d.loadRules()
	return d
}

func TestDialRules(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	d := rulesDaemon(t, config.Main{RulesOn: true, RulesDefault: "tunnel", RulesBlockDNS: true,
		Rules: []string{"DOMAIN-SUFFIX,ads.test,Block", "IP-CIDR,203.0.113.0/24,Block", "DST-PORT,9,Direct"}})
	if _, err := d.Dial("x.ads.test:443"); !errors.Is(err, errBlocked) {
		t.Fatalf("domain block: %v", err)
	}
	d.flows.learnName("tracker.ads.test.", []net.IP{net.ParseIP("198.51.100.7")}, 60)
	if _, err := d.Dial("198.51.100.7:443"); !errors.Is(err, errBlocked) {
		t.Fatalf("learned name block: %v", err)
	}
	if _, err := d.Dial("203.0.113.9:80"); !errors.Is(err, errBlocked) {
		t.Fatalf("cidr block: %v", err)
	}
	if _, err := d.Dial("example.com:443"); err == nil || errors.Is(err, errBlocked) {
		t.Fatalf("tunnel path without a pool must fail with no session, got %v", err)
	}
	if a, _, l := d.ruleForAddr(ln.Addr().String()); a != 0 || l != "" {
		t.Fatalf("loopback must stay on the tunnel path: %v %q", a, l)
	}
	n := 0
	d.flows.mu.Lock()
	for _, f := range d.flows.m {
		if f.account == "Blocked" {
			n++
		}
	}
	d.flows.mu.Unlock()
	if n != 3 {
		t.Fatalf("blocked flows %d", n)
	}
}

func TestDNSBlockAnswer(t *testing.T) {
	d := rulesDaemon(t, config.Main{RulesOn: true, RulesDefault: "tunnel", RulesBlockDNS: true,
		Rules: []string{"DOMAIN-SUFFIX,ok.ads.test,Direct", "DOMAIN-SUFFIX,ads.test,Block"}})
	s := &proxy.DNS{Block: d.dnsBlock}
	ask := func(name string, typ dnsmessage.Type) *dnsmessage.Message {
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, RecursionDesired: true})
		b.StartQuestions()
		b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(name), Type: typ, Class: dnsmessage.ClassINET})
		q, _ := b.Finish()
		out := proxy.BlockedAnswer(s, q)
		if out == nil {
			return nil
		}
		var m dnsmessage.Message
		if err := m.Unpack(out); err != nil {
			t.Fatal(err)
		}
		return &m
	}
	m := ask("x.ads.test.", dnsmessage.TypeA)
	if m == nil || m.ID != 7 || len(m.Answers) != 1 || m.Answers[0].Body.(*dnsmessage.AResource).A != [4]byte{} {
		t.Fatalf("A answer %+v", m)
	}
	if m := ask("x.ads.test.", dnsmessage.TypeAAAA); m == nil || len(m.Answers) != 1 {
		t.Fatal("AAAA answer")
	}
	if m := ask("a.ok.ads.test.", dnsmessage.TypeA); m != nil {
		t.Fatal("direct rule above must not be blocked")
	}
	if m := ask("example.com.", dnsmessage.TypeA); m != nil {
		t.Fatal("unmatched blocked")
	}
	d.flows.mu.Lock()
	for _, f := range d.flows.m {
		if f.account != "Blocked" || f.rule != "#2 ads.test" {
			t.Errorf("flow %q %q", f.account, f.rule)
		}
	}
	d.flows.mu.Unlock()
	if a, l := d.peekRule("1.2.3.4:443", "x.ok.ads.test"); a != "Direct" || l != "#1 ok.ads.test" {
		t.Errorf("peek %q %q", a, l)
	}
	if a, l := d.peekRule("1.2.3.4:443", ""); a != "Tunnel" || l != "MATCH" {
		t.Errorf("peek match %q %q", a, l)
	}
	if h := d.ruleEngine().Hits(); h[0] != 0 {
		t.Errorf("peek counted: %v", h)
	}
}

func TestDNSBlockMAC(t *testing.T) {
	d := rulesDaemon(t, config.Main{RulesOn: true, RulesDefault: "tunnel", RulesBlockDNS: true, Rules: []string{"DOMAIN-SUFFIX,ads.test,Block"}})
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 9, RecursionDesired: true})
	b.StartQuestions()
	b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("x.ads.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	b.StartAdditionals()
	var rh dnsmessage.ResourceHeader
	rh.SetEDNS0(1232, 0, false)
	b.OPTResource(rh, dnsmessage.OPTResource{Options: []dnsmessage.Option{{Code: 65001, Data: []byte{0xee, 0xc4, 0x1c, 0x83, 0xe1, 0xef}}, {Code: 10, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}}}})
	q, _ := b.Finish()
	clean, mac := proxy.TakeMAC(q)
	if mac != "ee:c4:1c:83:e1:ef" {
		t.Fatalf("mac %q", mac)
	}
	var m dnsmessage.Message
	if err := m.Unpack(clean); err != nil || m.ID != 9 || len(m.Additionals) != 1 {
		t.Fatalf("clean %v %+v", err, m)
	}
	if o := m.Additionals[0].Body.(*dnsmessage.OPTResource).Options; len(o) != 1 || o[0].Code != 10 {
		t.Fatalf("options %+v", o)
	}
	s := &proxy.DNS{Block: d.dnsBlock}
	if proxy.BlockedAnswer(s, q) == nil {
		t.Fatal("not blocked")
	}
	found := false
	d.flows.mu.Lock()
	for _, f := range d.flows.m {
		found = found || f.mac == "ee:c4:1c:83:e1:ef"
	}
	d.flows.mu.Unlock()
	if !found {
		t.Fatal("mac not kept on flow")
	}
	if c, m2 := proxy.TakeMAC(clean); m2 != "" || len(c) != len(clean) {
		t.Fatal("second take changed it")
	}
}

func TestRouting(t *testing.T) {
	rs := []string{"DOMAIN-SUFFIX,ads.test,Block", "DOMAIN-SUFFIX,bank.test,Direct"}
	d := rulesDaemon(t, config.Main{RulesOn: true, Routing: config.RouteGlobal, GlobalUse: config.MemberTunnel, RulesDefault: "tunnel", RulesBlockDNS: true, Rules: rs})
	if a, _, _ := d.ruleFor("x.ads.test", 443); a != rules.Block {
		t.Fatalf("global must keep blocks: %v", a)
	}
	if a, _, l := d.ruleFor("bank.test", 443); a != rules.Tunnel || l != "Global" {
		t.Fatalf("global ignores other rules: %v %q", a, l)
	}
	if !d.dnsBlock("x.ads.test.", "") {
		t.Fatal("global must answer blocked DNS")
	}
	d = rulesDaemon(t, config.Main{RulesOn: true, Routing: config.RouteGlobal, GlobalUse: "g:Bank", Rules: rs})
	if a, g, _ := d.ruleFor("example.com", 443); a != rules.Group || g != config.GlobalGroup {
		t.Fatalf("global to group: %v %q", a, g)
	}
	d = rulesDaemon(t, config.Main{RulesOn: false, Routing: config.RouteDirect, Rules: rs, RulesBlockDNS: true})
	if a, _, _ := d.ruleFor("x.ads.test", 443); a != rules.Direct {
		t.Fatalf("direct sends all direct: %v", a)
	}
	if d.dnsBlock("x.ads.test.", "") {
		t.Fatal("direct blocks nothing")
	}
}
