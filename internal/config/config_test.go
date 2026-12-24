package config

import (
	"strings"
	"testing"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/uci"
)

func TestNewOptions(t *testing.T) {
	ss, err := uci.Parse(strings.NewReader(`
config main 'main'
	option restart_modem '1'
	option modem_iface 'wwan0'
	option ip_prefix '114.12., 114.13.'
	option usage_quota_gb '100'

config profile 'p1'
	option name 'old'
	option host 'a'
	option user 'u'
	option expires '2026-11-01'

config profile 'p2'
	option name 'live'
	option host 'b'
	option user 'u'
	option expires '2099-01-01 10:00'
`))
	if err != nil {
		t.Fatal(err)
	}
	c, err := FromSections(ss)
	if err != nil {
		t.Fatal(err)
	}
	ip := c.Main.IP
	if ip.Method != "iface" || !ip.AfterFails || ip.Iface != "wwan0" || len(ip.Prefix) != 2 || c.Main.UsageQuotaGB != 100 {
		t.Fatalf("change ip %+v", ip)
	}
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.Local)
	if !c.Profiles[0].Expired(now) || c.Profiles[1].Expired(now) {
		t.Fatal("expiry")
	}
	if c.Profiles[0].Expired(time.Date(2026, 11, 1, 22, 0, 0, 0, time.Local)) {
		t.Fatal("date-only expiry should last the whole day")
	}
}

func TestDashboardAndXray(t *testing.T) {
	ss, err := uci.Parse(strings.NewReader(`
config main 'main'
	option profile 'p3'
	option bypass_id '1'
	list direct_domain '*.KlikBCA.com'

config profile 'p1'
	option name 'a'
	option host 'a'
	option user 'u'
	option order '1'

config profile 'p2'
	option name 'spare'
	option host 'b'
	option user 'u'
	option dashboard '0'
	option order '2'

config profile 'p3'
	option name 'x'
	option type 'xray'
	option host 'sg1.example.com'
	option uuid 'id'
	option x_sec 'reality'
	option x_net 'ws'
	option x_proto 'trojan'
	option pbk 'k'
	option order '3'
`))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := FromSections(ss)
	o := c.Ordered()
	if len(o) != 2 || o[0].Name != "x" || o[1].Name != "a" {
		t.Fatalf("ordered %v", o)
	}
	c.Main.Profile = "p2"
	if o := c.Ordered(); len(o) != 3 || o[0].Name != "spare" {
		t.Fatalf("hidden active profile must still be first: %v", o)
	}
	x := c.Profiles[2]
	if x.XProto != "vless" || x.XNet != "tcp" || x.Port != 443 || x.Label() != "Xray VLESS TCP REALITY" || x.Validate() != nil {
		t.Fatalf("xray %+v %s %v", x, x.Label(), x.Validate())
	}
	if !c.Main.BypassID || len(c.Main.DirectDomains) != 1 || c.Main.DirectDomains[0] != "klikbca.com" {
		t.Fatalf("main %+v", c.Main.DirectDomains)
	}
}

func TestModems(t *testing.T) {
	ss, err := uci.Parse(strings.NewReader(`
config main 'main'
	option ip_method 'at'
	option ip_name 'Telkomsel'
	option ip_prefix '10.0 - 10.19, 10.130-10.159'
	option ip_target 'auto'

config modem 'xl'
	option name 'XL Orbit'
	option ip_method 'hilink'
	option ip_every_h '6'

config modem 'off'
	option ip_method 'none'
`))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := FromSections(ss)
	m := c.Main.Modems
	if len(m) != 2 || m[0].ID != "main" || m[0].Name != "Telkomsel" || m[1].ID != "xl" || m[1].Name != "XL Orbit" {
		t.Fatalf("modems %+v", m)
	}
	if len(m[0].Prefix) != 2 || m[0].Prefix[0] != "10.0-10.19" || m[1].Iface != "" || m[1].EveryM != 360 || m[1].Prefix != nil {
		t.Fatalf("fields %+v", m)
	}
	if x, ok := c.Main.Modem("xl"); !ok || x.Method != "hilink" {
		t.Fatal("lookup")
	}
}

func TestBypassEntry(t *testing.T) {
	for in, want := range map[string]string{
		"1.2.3.4":            "1.2.3.4",
		" 10.0.0.5/8 # lan ": "10.0.0.0/8",
		"2001:db8::1":        "2001:db8::1",
		"2001:db8::/32":      "2001:db8::/32",
		"example.com":        "",
		"1.2.3.4-1.2.3.9":    "",
		"1.2.3.4; flush":     "",
		"# only a comment":   "",
	} {
		if got := bypassEntry(in); got != want {
			t.Errorf("bypassEntry(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQUICMode(t *testing.T) {
	for v, want := range map[string]string{"": "auto", "auto": "auto", "1": "on", "on": "on", "0": "off", "off": "off", "junk": "auto"} {
		if got := quicMode(v); got != want {
			t.Errorf("quicMode(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestXrayOverSlowDNS(t *testing.T) {
	ss, err := uci.Parse(strings.NewReader(`
config profile 'p1'
	option name 'xd'
	option type 'xray'
	option host 'sg1.example.com'
	option uuid 'id'
	option x_sec 'tls'
	option x_net 'grpc'
	option use_slowdns '1'
	option dns_domain 'ns.example.com'
	option dns_pubkey '0000000000000000000000000000000000000000000000000000000000000000'

config profile 'p2'
	option name 'ssh'
	option type 'ssh'
	option host 'h'
	option user 'u'
	option use_slowdns '0'
	option use_payload '1'
`))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := FromSections(ss)
	p, _ := c.Find("p1")
	if !p.UseDNS || p.XSec != "none" || p.XNet != "ws" || p.UsePayload {
		t.Fatalf("xray over slowdns: %+v", p)
	}
	if p.Label() != "Xray VLESS WS + SlowDNS" {
		t.Fatalf("label %q", p.Label())
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.DNSPubkey = "x"
	if p.Validate() == nil {
		t.Fatal("bad pubkey accepted")
	}
}

func TestXrayPayloadConfig(t *testing.T) {
	mk := func(opts map[string]string) Profile {
		s := uci.Section{Type: "profile", Name: "p1", Options: map[string]string{"type": "xray", "host": "sg1.test", "uuid": "u", "x_net": "ws", "use_payload": "1", "enhanced": "1", "proxy": "1.2.3.4:8080"}}
		for k, v := range opts {
			s.Options[k] = v
		}
		return readProfile(&s)
	}
	p := mk(nil)
	if !p.XPay || !p.Enhanced || p.Proxy != "1.2.3.4:8080" || p.XPayPos != "inside" || p.Label() != "Xray VLESS WS + Payload + Enhanced" {
		t.Fatalf("%+v %q", p, p.Label())
	}
	for _, o := range []map[string]string{{"x_sec": "reality", "pbk": "k"}, {"x_net": "grpc"}, {"use_slowdns": "1"}} {
		if p := mk(o); p.XPay || p.Enhanced || p.Proxy != "" {
			t.Fatalf("%v: payload should be off: %+v", o, p)
		}
	}
	if p := mk(map[string]string{"use_payload": "0"}); p.XPay || p.Enhanced || p.Proxy != "" {
		t.Fatalf("off: %+v", p)
	}
}

func TestGroups(t *testing.T) {
	sec := func(name string, o map[string]string, members ...string) *uci.Section {
		return &uci.Section{Type: "group", Name: name, Options: o, Lists: map[string][]string{"member": members}}
	}
	ss := []*uci.Section{
		sec("g1", map[string]string{"name": "Bank", "type": "select"}, "@tunnel", "p1", "p1", "@direct"),
		sec("g2", map[string]string{"name": "Direct"}),
		sec("g3", map[string]string{"name": "Bank"}),
		sec("g4", map[string]string{"name": "Game", "type": "weird", "fail": "block", "interval": "5"}),
	}
	for i := 0; i < 10; i++ {
		ss = append(ss, sec("x"+string(rune('a'+i)), map[string]string{"name": "G" + string(rune('a'+i))}))
	}
	c, err := FromSections(ss)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Groups) != MaxGroups {
		t.Fatalf("groups %d", len(c.Groups))
	}
	b, ok := c.Group("Bank")
	if !ok || len(b.Members) != 3 || b.Fail != "tunnel" || b.Interval != 300 {
		t.Fatalf("bank %+v", b)
	}
	g, _ := c.Group("Game")
	if g.Type != "select" || g.Fail != "block" || g.Interval != 300 {
		t.Fatalf("game %+v", g)
	}
	if _, ok := c.Group("Direct"); ok {
		t.Fatal("reserved name accepted")
	}
}

func TestRouting(t *testing.T) {
	main := func(o map[string]string) *Config {
		c, err := FromSections([]*uci.Section{{Type: "main", Name: "main", Options: o}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := main(map[string]string{"rules": "1"}); c.Main.Routing != RouteRule || !c.Main.RulesOn {
		t.Fatalf("old rules=1: %+v", c.Main.Routing)
	}
	if c := main(map[string]string{}); c.Main.Routing != RouteGlobal || c.Main.GlobalUse != MemberTunnel || len(c.Groups) != 0 {
		t.Fatalf("default: %q %q %d", c.Main.Routing, c.Main.GlobalUse, len(c.Groups))
	}
	if c := main(map[string]string{"routing": "direct", "rules": "1"}); c.Main.Routing != RouteDirect || c.Main.RulesOn {
		t.Fatal("direct turns the engine off")
	}
	c := main(map[string]string{"routing": "global", "global_use": "g:Bank"})
	if g, ok := c.Group(GlobalGroup); !ok || len(g.Members) != 1 || g.Members[0] != "g:Bank" {
		t.Fatalf("global group %+v", g)
	}
	if GroupNameOK("Global") {
		t.Fatal("global is reserved")
	}
}
