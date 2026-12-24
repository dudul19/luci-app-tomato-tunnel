package config

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/uci"
)

const DefaultPath = "/etc/config/tomato-tunnel"

type Main struct {
	Enabled       bool
	Profile       string
	NetMode       string
	SocksListen   string
	SocksPort     int
	RedirPort     int
	DNSPort       int
	LanIface      string
	WanIface      string
	Sessions      int
	CheckURL      string
	CheckInterval int
	CheckFail     int
	Failover      bool
	Policy        string
	RestartModem  bool
	ModemIface    string
	SSHCompat     string
	DNSMode       string
	DNSServer     string
	ManageDnsmasq bool
	Bypass        []string
	BypassID      bool
	RouterSelf    bool
	BalanceSticky bool
	UnifiedDelay  bool
	APIOn         bool
	APIListen     string
	APIPort       int
	APISecret     string
	FallbackBack  bool
	BlockQUIC     bool
	QUICMode      string
	BlockAds      bool
	DirectDomains []string
	RulesOn       bool
	Routing       string
	GlobalUse     string
	RulesDefault  string
	RulesBlockDNS bool
	Rules         []string
	RuleSets      []RuleSet
	RulesetEvery  int
	LogLevel      string
	UpdateRepo    string
	UpdateChannel string
	UpdateCheck   bool
	ExpiryWarn    int
	UsageResetDay int
	UsageQuotaGB  int
	IP            ChangeIP
	IPTarget      string
	Modems        []ChangeIP
}

type RuleSet struct {
	ID   string
	Name string
	URL  string
}

type ChangeIP struct {
	ID         string
	Name       string
	Method     string
	Iface      string
	ATPort     string
	ATOff      string
	ATOn       string
	MMModem    string
	HilinkAddr string
	HilinkUser string
	HilinkPass string
	ADBSerial  string
	Wait       int
	AfterFails bool
	AfterN     int
	EveryM     int
	Button     bool
	Prefix     []string
	MaxTries   int
}

type Profile struct {
	ID      string
	Alias   string
	Name    string
	Type    string
	fileIdx int

	UsePayload bool
	UseTLS     bool
	UseDNS     bool
	Enhanced   bool
	Insecure   bool
	Mode       string
	Host       string
	Port       int
	User       string
	Pass       string
	Bug        string
	UA         string
	Payload    string
	Proxy      string
	UDPGW      int
	SplitDelay int
	DNSDomain  string
	DNSResolv  string
	DNSPubkey  string
	DNSType    string
	DNSEdns    int
	DNSWindow  int
	DNSPolls   int
	DNSSockets int
	DNSRTOMax  int
	DNSEarly   bool
	Order      int
	Expires    string
	Dashboard  bool
	Wan        string
	Balance    bool
	Weight     int

	XProto   string
	UUID     string
	XNet     string
	XPath    string
	XHost    string
	XService string
	XMode    string
	XFlow    string
	XSec     string
	SNI      string
	FP       string
	PBK      string
	SID      string
	SpiderX  string
	VCN      string
	PCS      string
	XPay     bool
	XPayPos  string
	TLSName  string
}

func (p Profile) ExpiryTime() (time.Time, bool) {
	if p.Expires == "" {
		return time.Time{}, false
	}
	for _, f := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, p.Expires, time.Local); err == nil {
			if f == "2006-01-02" {
				t = t.Add(24*time.Hour - time.Second)
			}
			return t, true
		}
	}
	return time.Time{}, false
}

func (p Profile) Expired(now time.Time) bool {
	t, ok := p.ExpiryTime()
	return ok && now.After(t)
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

type Config struct {
	Main      Main
	Profiles  []Profile
	Schedules []Schedule
	Groups    []Group
}

type Group struct {
	ID       string
	Name     string
	Type     string
	Members  []string
	Now      string
	Fail     string
	Interval int
}

const (
	MemberTunnel = "@tunnel"
	MemberDirect = "@direct"
	MemberGroup  = "g:"
	MaxGroups    = 8
	GlobalGroup  = "GLOBAL"
	RouteRule    = "rule"
	RouteGlobal  = "global"
	RouteDirect  = "direct"
)

func GroupNameOK(n string) bool {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 40 || strings.ContainsAny(n, ",\"\n\r") {
		return false
	}
	switch strings.ToLower(n) {
	case "tunnel", "proxy", "direct", "block", "reject", "reject-drop", "match", "global", "tomato", "mode":
		return false
	}
	return true
}

func (c *Config) Group(name string) (Group, bool) {
	for _, g := range c.Groups {
		if g.Name == name {
			return g, true
		}
	}
	return Group{}, false
}

type Schedule struct {
	ID      string
	Time    string
	End     string
	Days    string
	Action  string
	Value   string
	Enabled bool
}

func (s Schedule) Due(t time.Time) bool {
	if !s.Enabled || s.Value == "" || s.Action == "tunnel" || t.Format("15:04") != s.Time {
		return false
	}
	wd := t.Weekday()
	switch s.Days {
	case "", "daily":
		return true
	case "weekdays":
		return wd >= time.Monday && wd <= time.Friday
	case "weekend":
		return wd == time.Saturday || wd == time.Sunday
	}
	short := strings.ToLower(wd.String()[:3])
	for _, d := range strings.Split(s.Days, ",") {
		if strings.TrimSpace(strings.ToLower(d)) == short {
			return true
		}
	}
	return false
}

func Load(path string) (*Config, error) {
	ss, err := uci.LoadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := FromSections(ss)
	if err != nil {
		return nil, err
	}
	c.aliasAnonymous(path)
	return c, nil
}

func (c *Config) aliasAnonymous(path string) {
	if !filepath.IsAbs(path) || filepath.Dir(path) != "/etc/config" {
		return
	}
	ids, ok := anonIDs(path)
	if !ok {
		return
	}
	for i := range c.Profiles {
		if k := c.Profiles[i].fileIdx; k < len(ids) {
			c.Profiles[i].Alias = ids[k]
		}
	}
}

var anonCache struct {
	sync.Mutex
	key string
	ids []string
}

func anonIDs(path string) ([]string, bool) {
	st, err := os.Stat(path)
	key := ""
	if err == nil {
		key = fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
		anonCache.Lock()
		if anonCache.key == key {
			ids := anonCache.ids
			anonCache.Unlock()
			return ids, true
		}
		anonCache.Unlock()
	}
	out, err := exec.Command("uci", "-X", "show", filepath.Base(path)).Output()
	if err != nil {
		return nil, false
	}
	var ids []string
	for _, l := range strings.Split(string(out), "\n") {
		if i := strings.Index(l, "=profile"); i > 0 && i == len(l)-len("=profile") && !strings.Contains(l[:i], "=") {
			parts := strings.SplitN(l[:i], ".", 2)
			if len(parts) == 2 && !strings.Contains(parts[1], ".") {
				ids = append(ids, parts[1])
			}
		}
	}
	if key != "" {
		anonCache.Lock()
		anonCache.key, anonCache.ids = key, ids
		anonCache.Unlock()
	}
	return ids, true
}

func FromSections(ss []*uci.Section) (*Config, error) {
	c := &Config{Main: defaults()}
	idx := 0
	var extra []ChangeIP
	for _, s := range ss {
		switch s.Type {
		case "main":
			readMain(&c.Main, s)
		case "modem":
			ip := modemDefaults()
			readModem(&ip, s)
			ip.ID, ip.Name = s.Name, s.Get("name", s.Name)
			if ip.ID == "" || ip.ID == "main" {
				ip.ID = fmt.Sprintf("modem%d", len(extra)+2)
			}
			if ip.Method != "none" {
				extra = append(extra, ip)
			}
		case "schedule":
			c.Schedules = append(c.Schedules, Schedule{ID: s.Name, Time: strings.TrimSpace(s.Get("time", "")), Days: s.Get("days", "daily"),
				Action: s.Get("action", "account"), Value: s.Get("value", ""), End: strings.TrimSpace(s.Get("end", "")), Enabled: s.Get("enabled", "1") != "0"})
		case "group":
			g := Group{ID: s.Name, Name: strings.TrimSpace(s.Get("name", "")), Type: oneOf(s.Get("type", "select"), "select", "select", "fastest", "fallback"),
				Now: strings.TrimSpace(s.Get("now", "")), Fail: oneOf(s.Get("fail", "tunnel"), "tunnel", "tunnel", "block"), Interval: n(s, "interval", 300, 60, 3600)}
			for _, m := range s.Lists["member"] {
				if m = strings.TrimSpace(m); m != "" && !slices.Contains(g.Members, m) {
					g.Members = append(g.Members, m)
				}
			}
			if GroupNameOK(g.Name) && len(c.Groups) < MaxGroups {
				if _, dup := c.Group(g.Name); !dup {
					c.Groups = append(c.Groups, g)
				}
			}
		case "ruleset":
			if s.Name != "" && validID.MatchString(s.Name) {
				c.Main.RuleSets = append(c.Main.RuleSets, RuleSet{ID: s.Name, Name: s.Get("name", s.Name), URL: strings.TrimSpace(s.Get("url", ""))})
			}
		case "profile":
			p := readProfile(s)
			if p.Order == 0 {
				p.Order = 1000 + idx
			}
			p.fileIdx = idx
			idx++
			c.Profiles = append(c.Profiles, p)
		}
	}
	sort.SliceStable(c.Profiles, func(i, j int) bool { return c.Profiles[i].Order < c.Profiles[j].Order })
	if c.Main.IP.Method != "none" {
		c.Main.Modems = append(c.Main.Modems, c.Main.IP)
	}
	c.Main.Modems = append(c.Main.Modems, extra...)
	if u := c.Main.GlobalUse; c.Main.Routing == RouteGlobal && u != MemberTunnel && u != MemberDirect {
		c.Groups = append(c.Groups, Group{ID: GlobalGroup, Name: GlobalGroup, Type: "select", Members: []string{u}, Now: u, Fail: "tunnel", Interval: 300})
	}
	return c, nil
}

func modemDefaults() ChangeIP {
	return ChangeIP{Method: "none", Iface: "wwan", ATPort: "/dev/ttyUSB2", ATOff: "AT+CFUN=4", ATOn: "AT+CFUN=1", MMModem: "0",
		HilinkAddr: "192.168.8.1", HilinkUser: "admin", Wait: 5, MaxTries: 5}
}

func (m *Main) Modem(id string) (ChangeIP, bool) {
	for _, x := range m.Modems {
		if x.ID == id {
			return x, true
		}
	}
	return ChangeIP{}, false
}

func defaults() Main {
	return Main{
		NetMode: "tun", SocksListen: "127.0.0.1", SocksPort: 1080, RedirPort: 12345, DNSPort: 5453,
		LanIface: "br-lan", Sessions: 1,
		CheckURL: "http://cp.cloudflare.com/generate_204", CheckInterval: 10, CheckFail: 3,
		Failover: true, Policy: "fallback", ModemIface: "wwan", SSHCompat: "auto", DNSMode: "tunnel", DNSServer: "1.1.1.1",
		ManageDnsmasq: true, LogLevel: "info", UpdateRepo: Repo, UpdateChannel: "stable", UpdateCheck: true,
		ExpiryWarn: 3, UsageResetDay: 1,
		IP: ChangeIP{Method: "none", Iface: "wwan", ATPort: "/dev/ttyUSB2", ATOff: "AT+CFUN=4", ATOn: "AT+CFUN=1", MMModem: "0",
			HilinkAddr: "192.168.8.1", HilinkUser: "admin", Wait: 5, AfterN: 3, Button: true, MaxTries: 5},
	}
}

func readMain(m *Main, s *uci.Section) {
	m.Enabled = b(s, "enabled", m.Enabled)
	m.Profile = s.Get("profile", m.Profile)
	m.NetMode = oneOf(s.Get("net_mode", m.NetMode), m.NetMode, "tun", "redirect", "socks")
	m.SocksListen = s.Get("socks_listen", m.SocksListen)
	m.SocksPort = n(s, "socks_port", m.SocksPort, 1, 65535)
	m.RedirPort = n(s, "redir_port", m.RedirPort, 1, 65535)
	m.DNSPort = n(s, "dns_port", m.DNSPort, 1, 65535)
	m.LanIface = s.Get("lan_iface", m.LanIface)
	m.WanIface = s.Get("wan_iface", m.WanIface)
	m.Sessions = n(s, "sessions", m.Sessions, 1, 4)
	m.CheckURL = s.Get("check_url", m.CheckURL)
	m.CheckInterval = n(s, "check_interval", m.CheckInterval, 2, 600)
	m.CheckFail = n(s, "check_fail", m.CheckFail, 1, 20)
	m.Failover = b(s, "failover", m.Failover)
	pol := "manual"
	if m.Failover {
		pol = "fallback"
	}
	m.Policy = oneOf(s.Get("policy", pol), pol, "manual", "fallback", "auto", "balance")
	m.RestartModem = b(s, "restart_modem", m.RestartModem)
	m.ModemIface = s.Get("modem_iface", m.ModemIface)
	m.SSHCompat = oneOf(s.Get("ssh_compat", m.SSHCompat), m.SSHCompat, "auto", "legacy", "modern")
	m.DNSMode = oneOf(s.Get("dns_mode", m.DNSMode), m.DNSMode, "tunnel", "off")
	m.DNSServer = s.Get("dns_server", m.DNSServer)
	m.ManageDnsmasq = b(s, "manage_dnsmasq", m.ManageDnsmasq)
	m.LogLevel = oneOf(s.Get("log_level", m.LogLevel), m.LogLevel, "info", "debug", "error")
	m.UpdateRepo = Repo
	m.UpdateChannel = oneOf(s.Get("update_channel", m.UpdateChannel), m.UpdateChannel, "stable", "beta")
	m.ExpiryWarn = n(s, "expiry_warn", m.ExpiryWarn, 0, 60)
	m.UsageResetDay = n(s, "usage_reset_day", m.UsageResetDay, 1, 28)
	m.UsageQuotaGB = n(s, "usage_quota_gb", m.UsageQuotaGB, 0, 1000000)
	ip := &m.IP
	if m.RestartModem {
		ip.Method, ip.AfterFails = "iface", true
		if m.ModemIface != "" {
			ip.Iface = m.ModemIface
		}
	}
	readModem(ip, s)
	ip.ID, ip.Name = "main", s.Get("ip_name", "Modem 1")
	ip.AfterFails = b(s, "ip_after_fails", ip.AfterFails)
	ip.AfterN = n(s, "ip_after_n", ip.AfterN, 1, 50)
	ip.Button = b(s, "ip_button", ip.Button)
	m.IPTarget = s.Get("ip_target", "auto")
	m.BypassID = b(s, "bypass_id", m.BypassID)
	m.RouterSelf = b(s, "router_self", true)
	m.BalanceSticky = b(s, "balance_sticky", false)
	m.UnifiedDelay = b(s, "unified_delay", true)
	m.APIOn = b(s, "api_enabled", true)
	m.APIListen = s.Get("api_listen", "0.0.0.0")
	m.APIPort = n(s, "api_port", 9696, 1, 65535)
	m.APISecret = s.Get("api_secret", "")
	m.FallbackBack = b(s, "fallback_return", true)
	m.QUICMode = quicMode(s.Options["block_quic"])
	m.BlockQUIC = m.QUICMode != "off"
	m.BlockAds = b(s, "block_ads", m.BlockAds)
	for _, v := range s.Lists["direct_domain"] {
		v = strings.ToLower(strings.TrimSpace(strings.SplitN(v, "#", 2)[0]))
		v = strings.TrimPrefix(strings.TrimPrefix(v, "*."), ".")
		if v != "" && !strings.ContainsAny(v, " /\\\"") {
			m.DirectDomains = append(m.DirectDomains, v)
		}
	}
	m.Routing = oneOf(s.Get("routing", ""), "", RouteRule, RouteGlobal, RouteDirect)
	if m.Routing == "" {
		m.Routing = RouteGlobal
		if b(s, "rules", false) {
			m.Routing = RouteRule
		}
	}
	m.RulesOn = m.Routing != RouteDirect
	m.GlobalUse = strings.TrimSpace(s.Get("global_use", MemberTunnel))
	if m.GlobalUse == "" {
		m.GlobalUse = MemberTunnel
	}
	m.RulesDefault = strings.TrimSpace(s.Get("rules_default", "tunnel"))
	if m.RulesDefault == "" {
		m.RulesDefault = "tunnel"
	}
	m.RulesBlockDNS = s.Get("rules_block", "dns") != "conn"
	m.RulesetEvery = n(s, "ruleset_every", 24, 0, 24*30)
	for _, v := range s.Lists["rule"] {
		if v = strings.TrimSpace(v); v != "" {
			m.Rules = append(m.Rules, v)
		}
	}
	for _, v := range s.Lists["bypass"] {
		if v = bypassEntry(v); v != "" {
			m.Bypass = append(m.Bypass, v)
		}
	}
}

func bypassEntry(v string) string {
	v = strings.TrimSpace(strings.SplitN(v, "#", 2)[0])
	if v == "" {
		return ""
	}
	if _, n, err := net.ParseCIDR(v); err == nil {
		return n.String()
	}
	if ip := net.ParseIP(v); ip != nil {
		return ip.String()
	}
	return ""
}

var reDash = regexp.MustCompile(`\s*-\s*`)

func readModem(ip *ChangeIP, s *uci.Section) {
	ip.Method = oneOf(s.Get("ip_method", ip.Method), ip.Method, "none", "iface", "at", "mm", "hilink", "adb")
	ip.Iface = s.Get("ip_iface", ip.Iface)
	ip.ATPort = s.Get("at_port", ip.ATPort)
	ip.ATOff = s.Get("at_off", ip.ATOff)
	ip.ATOn = s.Get("at_on", ip.ATOn)
	ip.MMModem = s.Get("mm_modem", ip.MMModem)
	ip.HilinkAddr = s.Get("hilink_addr", ip.HilinkAddr)
	ip.HilinkUser = s.Get("hilink_user", ip.HilinkUser)
	ip.HilinkPass = s.Get("hilink_pass", ip.HilinkPass)
	ip.ADBSerial = s.Get("adb_serial", ip.ADBSerial)
	if _, set := s.Options["ip_iface"]; !set && (ip.Method == "hilink" || ip.Method == "adb") {
		ip.Iface = ""
	}
	ip.Wait = n(s, "ip_wait", ip.Wait, 1, 120)
	if h := n(s, "ip_every_h", -1, 0, 168); h >= 0 {
		ip.EveryM = h * 60
	}
	ip.EveryM = n(s, "ip_every_m", ip.EveryM, 0, 10080)
	ip.MaxTries = n(s, "ip_max_tries", ip.MaxTries, 1, 20)
	ip.Prefix = nil
	pre := reDash.ReplaceAllString(s.Get("ip_prefix", ""), "-")
	for _, v := range strings.FieldsFunc(pre, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' }) {
		ip.Prefix = append(ip.Prefix, v)
	}
}

func readProfile(s *uci.Section) Profile {
	p := Profile{
		ID:         s.Name,
		Name:       s.Get("name", s.Name),
		Type:       oneOf(s.Get("type", "ssh"), "ssh", "ssh", "zivpn", "xray"),
		Mode:       oneOf(s.Get("mode", ""), "", "direct", "payload", "ssl", "ws", "wss", "dns"),
		Enhanced:   b(s, "enhanced", false),
		Insecure:   b(s, "insecure", true),
		Host:       strings.TrimSpace(s.Get("host", "")),
		User:       s.Get("user", ""),
		Pass:       s.Get("pass", ""),
		Bug:        strings.TrimSpace(s.Get("bug", "")),
		UA:         s.Get("ua", ""),
		Payload:    s.Get("payload", ""),
		Proxy:      strings.TrimSpace(s.Get("proxy", "")),
		UDPGW:      n(s, "udpgw", 7300, 0, 65535),
		SplitDelay: n(s, "split_delay", 1000, 0, 10000),
		DNSDomain:  strings.TrimSpace(s.Get("dns_domain", "")),
		DNSResolv:  strings.TrimSpace(s.Get("dns_resolver", "1.1.1.1")),
		DNSPubkey:  strings.TrimSpace(s.Get("dns_pubkey", "")),
		DNSType:    oneOf(strings.ToLower(s.Get("dns_type", "auto")), "auto", "auto", "txt", "null", "cname", "https", "svcb", "dnskey", "a", "aaaa", "ns", "mx", "srv"),
		DNSEdns:    n(s, "dns_edns", 1400, 512, 4096),
		DNSWindow:  n(s, "dns_kcp_window", 512, 32, 4096),
		DNSPolls:   n(s, "dns_polls", 1, 0, 4),
		DNSSockets: n(s, "dns_sockets", 1, 1, 16),
		DNSRTOMax:  n(s, "dns_rto_max", 0, 0, 60000),
		DNSEarly:   b(s, "dns_early_resend", true),
		Order:      n(s, "order", 0, 0, 100000),
		Expires:    strings.TrimSpace(s.Get("expires", "")),
		Dashboard:  b(s, "dashboard", true),
		Wan:        s.Get("wan", ""),
		Balance:    b(s, "balance", true),
		Weight:     n(s, "balance_weight", 1, 1, 5),
		XProto:     oneOf(strings.ToLower(s.Get("x_proto", "vless")), "vless", "vless", "vmess", "trojan"),
		UUID:       strings.TrimSpace(s.Get("uuid", "")),
		XNet:       oneOf(strings.ToLower(s.Get("x_net", "tcp")), "tcp", "tcp", "ws", "httpupgrade", "grpc", "xhttp"),
		XPath:      strings.TrimSpace(s.Get("x_path", "")),
		XHost:      strings.TrimSpace(s.Get("x_host", "")),
		XService:   strings.TrimSpace(s.Get("x_service", "")),
		XMode:      oneOf(s.Get("x_mode", "auto"), "auto", "auto", "packet-up", "stream-up", "stream-one"),
		XFlow:      oneOf(s.Get("x_flow", ""), "", "", "xtls-rprx-vision"),
		XSec:       oneOf(strings.ToLower(s.Get("x_sec", "none")), "none", "none", "tls", "reality"),
		SNI:        strings.TrimSpace(s.Get("sni", "")),
		FP:         oneOf(strings.ToLower(s.Get("fp", "chrome")), "chrome", "chrome", "firefox", "safari", "ios", "android", "edge", "random", "randomized"),
		PBK:        strings.TrimSpace(s.Get("pbk", "")),
		SID:        strings.TrimSpace(s.Get("sid", "")),
		SpiderX:    strings.TrimSpace(s.Get("spx", "")),
		VCN:        strings.TrimSpace(s.Get("vcn", "")),
		PCS:        strings.TrimSpace(s.Get("pcs", "")),
		XPayPos:    oneOf(s.Get("x_paypos", "inside"), "inside", "inside", "before"),
	}

	switch p.Mode {
	case "payload", "ws":
		p.UsePayload = true
	case "ssl":
		p.UseTLS = true
	case "wss":
		p.UseTLS, p.UsePayload = true, true
	case "dns":
		p.UseDNS = true
	}
	p.UsePayload = b(s, "use_payload", p.UsePayload)
	p.UseTLS = b(s, "use_tls", p.UseTLS)
	p.UseDNS = b(s, "use_slowdns", p.UseDNS)
	if !p.UsePayload {
		p.Enhanced = false
	}
	if p.Type == "zivpn" || p.Type == "xray" {
		xdns := p.Type == "xray" && b(s, "use_slowdns", false)
		xpay := p.Type == "xray" && !xdns && b(s, "use_payload", false)
		xenh := xpay && b(s, "enhanced", false)
		proxy := p.Proxy
		p.UsePayload, p.UseTLS, p.UseDNS, p.Enhanced, p.Proxy, p.UDPGW = false, false, xdns, false, "", 0
		if xpay {
			p.XPay, p.Enhanced, p.Proxy = true, xenh, proxy
		}
	}
	if p.Type == "xray" {
		p.normalizeXray()
	}
	p.Mode = p.Label()
	def := DefaultPort(p.UseTLS, p.UsePayload)
	switch p.Type {
	case "zivpn":
		def = 5667
	case "xray":
		def = 443
		if p.XSec == "none" {
			def = 80
		}
	}
	p.Port = n(s, "port", def, 1, 65535)
	if p.UA == "" {
		p.UA = "Dalvik/2.1.0 (Linux; U; Android 13)"
	}
	return p
}

func DefaultPort(useTLS, usePayload bool) int {
	switch {
	case useTLS:
		return 443
	case usePayload:
		return 80
	}
	return 22
}

func (p *Profile) normalizeXray() {
	if p.UseDNS {

		p.XSec = "none"
		if p.XNet == "tcp" || p.XNet == "grpc" {
			p.XNet = "ws"
		}
	}
	if p.XSec == "reality" {
		p.XProto = "vless"
		if p.XNet == "ws" || p.XNet == "httpupgrade" {
			p.XNet = "tcp"
		}
	}
	if p.XProto != "vless" || p.XNet != "tcp" || p.XSec == "none" {
		p.XFlow = ""
	}
	if p.XPay && !p.XPayOK() {
		p.XPay, p.Enhanced, p.Proxy = false, false, ""
	}
	if p.XPay {
		p.XFlow = ""
	}
}

func (p Profile) XPayOK() bool {
	return !p.UseDNS && p.XSec != "reality" && (p.XNet == "tcp" || p.XNet == "ws" || p.XNet == "httpupgrade")
}

var xNetName = map[string]string{"tcp": "TCP", "ws": "WS", "httpupgrade": "HTTPUpgrade", "grpc": "gRPC", "xhttp": "XHTTP"}
var xProtoName = map[string]string{"vless": "VLESS", "vmess": "VMess", "trojan": "Trojan"}

func (p Profile) XrayLabel() string {
	l := xProtoName[p.XProto] + " " + xNetName[p.XNet]
	switch p.XSec {
	case "tls":
		l += " TLS"
	case "reality":
		l += " REALITY"
	}
	if p.UseDNS {
		l += " + SlowDNS"
	}
	if p.XPay {
		l += " + Payload"
		if p.Enhanced {
			l += " + Enhanced"
		}
	}
	return l
}

func (p Profile) Label() string {
	if p.Type == "zivpn" {
		return "ZiVPN (UDP)"
	}
	if p.Type == "xray" {
		return "Xray " + p.XrayLabel()
	}
	l := "SSH"
	if !p.UsePayload && !p.UseTLS && !p.UseDNS {
		return "SSH Direct"
	}
	if p.UsePayload {
		l += " + Payload"
	}
	if p.UseTLS {
		l += " + TLS"
	}
	if p.Enhanced && p.UsePayload {
		l += " + Enhanced"
	}
	if p.UseDNS {
		l += " + SlowDNS"
	}
	return l
}

func (p Profile) Validate() error {
	if p.Type == "xray" {
		if p.Host == "" {
			return fmt.Errorf("profile %q: server address is empty", p.Name)
		}
		if p.XProto == "trojan" && p.Pass == "" {
			return fmt.Errorf("profile %q: Trojan password is empty", p.Name)
		}
		if p.XProto != "trojan" && p.UUID == "" {
			return fmt.Errorf("profile %q: UUID is empty", p.Name)
		}
		if p.XSec == "reality" && p.PBK == "" {
			return fmt.Errorf("profile %q: REALITY needs the public key (pbk)", p.Name)
		}
		if p.UseDNS && (p.DNSDomain == "" || len(p.DNSPubkey) != 64) {
			return fmt.Errorf("profile %q: SlowDNS needs NS domain and a 64-hex public key", p.Name)
		}
		if p.XPay && p.Proxy != "" && !strings.Contains(strings.ToLower(p.Proxy), "[rotate=") && !strings.Contains(strings.ToLower(p.Proxy), "[random=") {
			if _, _, err := net.SplitHostPort(p.Proxy); err != nil {
				return fmt.Errorf("profile %q: remote proxy must be host:port", p.Name)
			}
		}
		return nil
	}
	if p.Type == "zivpn" {
		if p.Host == "" {
			return fmt.Errorf("profile %q: server host is empty", p.Name)
		}
		if p.Pass == "" {
			return fmt.Errorf("profile %q: ZiVPN password is empty", p.Name)
		}
		return nil
	}
	if p.Host == "" && !p.UseDNS {
		return fmt.Errorf("profile %q: server host is empty", p.Name)
	}
	if p.User == "" {
		return fmt.Errorf("profile %q: username is empty", p.Name)
	}
	if p.UseDNS && (p.DNSDomain == "" || len(p.DNSPubkey) != 64) {
		return fmt.Errorf("profile %q: SlowDNS needs NS domain and a 64-hex public key", p.Name)
	}
	if p.Proxy != "" && !strings.Contains(strings.ToLower(p.Proxy), "[rotate=") && !strings.Contains(strings.ToLower(p.Proxy), "[random=") {
		if _, _, err := net.SplitHostPort(p.Proxy); err != nil {
			return fmt.Errorf("profile %q: remote proxy must be host:port", p.Name)
		}
	}
	return nil
}

func (c *Config) Ordered() []Profile {
	if len(c.Profiles) == 0 {
		return nil
	}
	start := 0
	for i, p := range c.Profiles {
		if p.ID == c.Main.Profile || (p.Alias != "" && p.Alias == c.Main.Profile) {
			start = i
			break
		}
	}
	out := []Profile{c.Profiles[start]}
	for _, p := range append(append([]Profile{}, c.Profiles[start+1:]...), c.Profiles[:start]...) {
		if p.Dashboard {
			out = append(out, p)
		}
	}
	return out
}

func (c *Config) Find(id string) (Profile, bool) {
	for _, p := range c.Profiles {
		if p.ID == id || p.Name == id || (p.Alias != "" && p.Alias == id) {
			return p, true
		}
	}
	return Profile{}, false
}

const Repo = "dudul19/luci-app-tomato-tunnel"

func quicMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "on", "yes", "true", "enabled":
		return "on"
	case "0", "off", "no", "false", "disabled":
		return "off"
	}
	return "auto"
}

func b(s *uci.Section, k string, def bool) bool {
	v, ok := s.Options[k]
	if !ok {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "on", "yes", "true", "enabled":
		return true
	}
	return false
}

func n(s *uci.Section, k string, def, lo, hi int) int {
	v, ok := s.Options[k]
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	x, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || x < lo || x > hi {
		return def
	}
	return x
}

func oneOf(v, def string, allowed ...string) string {
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return def
}
