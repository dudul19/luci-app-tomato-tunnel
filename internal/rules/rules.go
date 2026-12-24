package rules

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

type Action uint8

const (
	Tunnel Action = iota
	Direct
	Block
	Group
)

func (a Action) String() string {
	switch a {
	case Direct:
		return "Direct"
	case Block:
		return "Block"
	}
	return "Tunnel"
}

func ParseAction(s string) (Action, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "tunnel", "proxy":
		return Tunnel, true
	case "direct":
		return Direct, true
	case "block", "reject", "reject-drop":
		return Block, true
	}
	return Tunnel, false
}

const (
	TDomain  = "DOMAIN"
	TSuffix  = "DOMAIN-SUFFIX"
	TKeyword = "DOMAIN-KEYWORD"
	TCIDR    = "IP-CIDR"
	TCIDR6   = "IP-CIDR6"
	TGeoIP   = "GEOIP"
	TPort    = "DST-PORT"
	TSet     = "RULE-SET"
	TMatch   = "MATCH"
)

var Types = []string{TSuffix, TDomain, TKeyword, TCIDR, TCIDR6, TGeoIP, TPort, TSet}

type Rule struct {
	Type   string
	Value  string
	Action Action
	Target string

	prefix netip.Prefix
	lo, hi int
	list   *List
}

func (r Rule) String() string { return r.Type + "," + r.Value + "," + r.ActionName() }

func (r Rule) ActionName() string {
	if r.Action == Group {
		return r.Target
	}
	return r.Action.String()
}

func (r Rule) Label(i int) string {
	if r.Type == TSet && r.list != nil && r.list.Name != "" {
		return fmt.Sprintf("#%d %s", i+1, r.list.Name)
	}
	return fmt.Sprintf("#%d %s", i+1, r.Value)
}

func Parse(line string) (Rule, error) {
	f := strings.Split(line, ",")
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	if len(f) < 3 {
		return Rule{}, fmt.Errorf("needs TYPE,VALUE,ACTION")
	}
	r := Rule{Type: strings.ToUpper(f[0]), Value: f[1]}
	a, ok := ParseAction(f[2])
	if !ok {
		if f[2] == "" {
			return Rule{}, fmt.Errorf("action is empty")
		}
		a, r.Target = Group, f[2]
	}
	r.Action = a
	switch r.Type {
	case TDomain, TSuffix, TKeyword:
		r.Value = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(r.Value), "."), ".")
		r.Value = strings.TrimPrefix(r.Value, "*.")
		if r.Value == "" || strings.ContainsAny(r.Value, " /\\\"'") {
			return Rule{}, fmt.Errorf("bad site %q", f[1])
		}
	case TCIDR, TCIDR6:
		p, err := parsePrefix(r.Value)
		if err != nil {
			return Rule{}, err
		}
		r.prefix, r.Value = p, p.String()
	case TGeoIP:
		r.Value = strings.ToUpper(r.Value)
		if r.Value != "ID" {
			return Rule{}, fmt.Errorf("only GEOIP,ID is available")
		}
	case TPort:
		lo, hi, err := parsePorts(r.Value)
		if err != nil {
			return Rule{}, err
		}
		r.lo, r.hi = lo, hi
	case TSet:
		if r.Value == "" {
			return Rule{}, fmt.Errorf("rule-set name is empty")
		}
	default:
		return Rule{}, fmt.Errorf("%s is not supported on the router", r.Type)
	}
	return r, nil
}

func parsePrefix(s string) (netip.Prefix, error) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), nil
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	return netip.Prefix{}, fmt.Errorf("bad IP or CIDR %q", s)
}

func parsePorts(s string) (int, int, error) {
	a, b, rng := strings.Cut(s, "-")
	lo, err := strconv.Atoi(strings.TrimSpace(a))
	if err != nil || lo < 1 || lo > 65535 {
		return 0, 0, fmt.Errorf("bad port %q", s)
	}
	hi := lo
	if rng {
		if hi, err = strconv.Atoi(strings.TrimSpace(b)); err != nil || hi < lo || hi > 65535 {
			return 0, 0, fmt.Errorf("bad port range %q", s)
		}
	}
	return lo, hi, nil
}

type Config struct {
	Enabled   bool
	Default   Action
	DefGroup  string
	Groups    map[string]bool
	BlockDNS  bool
	Rules     []string
	Sets      map[string]string
	Dir       string
	GeoIDFile string
}

type Engine struct {
	rules    []Rule
	def      Action
	defGroup string
	blockDNS bool
	hasName  bool
	hits     []atomic.Int64
	Lists    map[string]*List
	Skipped  []string
}

func New(c Config) *Engine {
	e := &Engine{Lists: map[string]*List{}}
	if !c.Enabled {
		return e
	}
	e.def, e.blockDNS = c.Default, c.BlockDNS
	if e.def == Group {
		if c.Groups[c.DefGroup] {
			e.defGroup = c.DefGroup
		} else {
			e.def = Tunnel
			e.Skipped = append(e.Skipped, "MATCH,"+c.DefGroup+": group not found, using Tunnel")
		}
	}
	var geo *List
	for _, line := range c.Rules {
		r, err := Parse(line)
		if err != nil {
			e.Skipped = append(e.Skipped, line+": "+err.Error())
			continue
		}
		if r.Action == Group && !c.Groups[r.Target] {
			e.Skipped = append(e.Skipped, line+": group not found")
			continue
		}
		switch r.Type {
		case TSet:
			l, ok := e.Lists[r.Value]
			if !ok {
				if r.Value == BuiltinAds {
					l = builtinAds()
				} else {
					name, known := c.Sets[r.Value]
					if !known {
						e.Skipped = append(e.Skipped, line+": rule-set not found")
						continue
					}
					var err error
					l, err = LoadList(ListPath(c.Dir, r.Value))
					if err != nil {
						l = &List{}
					}
					l.Name = name
				}
				e.Lists[r.Value] = l
			}
			r.list = l
			if l.Domains() > 0 {
				e.hasName = true
			}
		case TGeoIP:
			if geo == nil {
				geo = &List{Name: "Indonesian IPs"}
				geo.loadCIDRFile(c.GeoIDFile)
				geo.finish()
			}
			r.list = geo
		case TDomain, TSuffix, TKeyword:
			e.hasName = true
		}
		e.rules = append(e.rules, r)
	}
	e.hits = make([]atomic.Int64, len(e.rules)+1)
	return e
}

func (e *Engine) On() bool { return e != nil && (len(e.rules) > 0 || e.def != Tunnel) }

func (e *Engine) Rules() []Rule { return e.rules }

func (e *Engine) Default() Action { return e.def }

func (e *Engine) DefaultName() string {
	if e.def == Group {
		return e.defGroup
	}
	return e.def.String()
}

func (e *Engine) Target(i int) string {
	if e == nil {
		return ""
	}
	if i < 0 || i >= len(e.rules) {
		return e.defGroup
	}
	return e.rules[i].Target
}

func (e *Engine) BlockDNS() bool { return e != nil && e.blockDNS && e.hasName }

func (e *Engine) Hits() []int64 {
	out := make([]int64, len(e.hits))
	for i := range e.hits {
		out[i] = e.hits[i].Load()
	}
	return out
}

func (e *Engine) count(i int) {
	if i < 0 {
		i = len(e.rules)
	}
	if i < len(e.hits) {
		e.hits[i].Add(1)
	}
}

func (e *Engine) Label(i int) string {
	if i < 0 || i >= len(e.rules) {
		return "MATCH"
	}
	return e.rules[i].Label(i)
}

type Query struct {
	Name string
	IP   netip.Addr
	Port int
}

func (r *Rule) match(q Query) bool {
	switch r.Type {
	case TDomain:
		return q.Name != "" && q.Name == r.Value
	case TSuffix:
		return q.Name != "" && (q.Name == r.Value || strings.HasSuffix(q.Name, "."+r.Value))
	case TKeyword:
		return q.Name != "" && strings.Contains(q.Name, r.Value)
	case TCIDR, TCIDR6:
		return q.IP.IsValid() && r.prefix.Contains(q.IP.Unmap())
	case TPort:
		return q.Port >= r.lo && q.Port <= r.hi
	case TGeoIP:
		return q.IP.IsValid() && r.list.HasIP(q.IP)
	case TSet:
		return r.list.Match(q)
	}
	return false
}

func (e *Engine) Match(q Query) (Action, int) {
	a, i := e.Peek(q)
	if e != nil && (i >= 0 || len(e.rules) > 0 || e.def != Tunnel) {
		e.count(i)
	}
	return a, i
}

func (e *Engine) Peek(q Query) (Action, int) {
	if e == nil {
		return Tunnel, -1
	}
	q.Name = normName(q.Name)
	for i := range e.rules {
		if e.rules[i].match(q) {
			return e.rules[i].Action, i
		}
	}
	return e.def, -1
}

func (e *Engine) MatchBlock(q Query) (bool, int) {
	if e == nil || len(e.rules) == 0 {
		return false, -1
	}
	a, i := e.Peek(q)
	if a != Block || i < 0 {
		return false, -1
	}
	e.count(i)
	return true, i
}

func (e *Engine) BlockName(name string) (bool, int) {
	if !e.BlockDNS() {
		return false, -1
	}
	q := Query{Name: normName(name)}
	if q.Name == "" {
		return false, -1
	}
	for i := range e.rules {
		r := &e.rules[i]
		switch r.Type {
		case TDomain, TSuffix, TKeyword:
		case TSet:
			if r.list.Domains() == 0 {
				continue
			}
		default:
			continue
		}
		if r.match(q) {
			if r.Action == Block {
				e.count(i)
				return true, i
			}
			return false, i
		}
	}
	return false, -1
}

func (e *Engine) Explain(name string, ip netip.Addr, port int) []int {
	q := Query{Name: normName(name), IP: ip, Port: port}
	var out []int
	for i := range e.rules {
		if e.rules[i].match(q) {
			out = append(out, i)
		}
	}
	return out
}

func normName(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

type List struct {
	Name    string
	full    nameSet
	suffix  nameSet
	kw      []string
	v4      []v4range
	v6      []netip.Prefix
	ranges4 []netip.Prefix
	ports   []v4range
}

type v4range struct{ lo, hi uint32 }

func (l *List) Domains() int {
	if l == nil {
		return 0
	}
	return l.full.Len() + l.suffix.Len() + len(l.kw)
}

func (l *List) Size() int {
	if l == nil {
		return 0
	}
	return l.Domains() + len(l.ranges4) + len(l.v6) + len(l.ports)
}

func (l *List) Match(q Query) bool {
	if l == nil {
		return false
	}
	if q.Name != "" && l.HasName(q.Name) {
		return true
	}
	if q.Port > 0 {
		for _, p := range l.ports {
			if uint32(q.Port) >= p.lo && uint32(q.Port) <= p.hi {
				return true
			}
		}
	}
	return q.IP.IsValid() && l.HasIP(q.IP)
}

func (l *List) HasName(n string) bool {
	if l.full.Has(n) {
		return true
	}
	if l.suffix.Len() > 0 {
		s := n
		for {
			if l.suffix.Has(s) {
				return true
			}
			i := strings.IndexByte(s, '.')
			if i < 0 {
				break
			}
			s = s[i+1:]
		}
	}
	for _, k := range l.kw {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

func (l *List) HasIP(a netip.Addr) bool {
	a = a.Unmap()
	if a.Is4() {
		b := a.As4()
		x := binary.BigEndian.Uint32(b[:])
		i := sort.Search(len(l.v4), func(i int) bool { return l.v4[i].hi >= x })
		return i < len(l.v4) && l.v4[i].lo <= x
	}
	for _, p := range l.v6 {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func (l *List) addPrefix(p netip.Prefix) {
	p = p.Masked()
	if p.Addr().Is4() {
		b := p.Addr().As4()
		lo := binary.BigEndian.Uint32(b[:])
		hi := lo | (uint32(0xffffffff) >> uint(p.Bits()))
		if p.Bits() == 0 {
			hi = 0xffffffff
		}
		l.v4 = append(l.v4, v4range{lo, hi})
		l.ranges4 = append(l.ranges4, p)
		return
	}
	l.v6 = append(l.v6, p)
}

func (l *List) finish() {
	sort.Slice(l.v4, func(i, j int) bool { return l.v4[i].lo < l.v4[j].lo })
	var m []v4range
	for _, r := range l.v4 {
		if n := len(m); n > 0 && r.lo <= m[n-1].hi+1 && m[n-1].hi != 0xffffffff {
			if r.hi > m[n-1].hi {
				m[n-1].hi = r.hi
			}
			continue
		}
		m = append(m, r)
	}
	l.v4 = m
}

func (l *List) Prefixes() []string {
	var out []string
	for _, p := range l.ranges4 {
		out = append(out, p.String())
	}
	for _, p := range l.v6 {
		out = append(out, p.String())
	}
	return out
}

func (l *List) loadCIDRFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if p, err := parsePrefix(strings.TrimSpace(sc.Text())); err == nil {
			l.addPrefix(p)
		}
	}
}

const BuiltinAds = "builtin_ads"

var AdDomains = []string{
	"doubleclick.net", "googlesyndication.com", "googleadservices.com", "google-analytics.com",
	"adservice.google.com", "pagead2.googlesyndication.com", "admob.com", "app-measurement.com",
	"applovin.com", "applvn.com", "unityads.unity3d.com", "adcolony.com", "vungle.com", "inmobi.com",
	"chartboost.com", "mopub.com", "taboola.com", "outbrain.com", "criteo.com", "criteo.net",
	"adnxs.com", "moatads.com", "scorecardresearch.com", "ads-api.tiktok.com", "analytics.tiktok.com",
	"ads.youtube.com", "adsafeprotected.com", "pubmatic.com", "rubiconproject.com", "openx.net",
	"smaato.net", "startappservice.com", "ironsrc.mobi", "supersonicads.com", "yandexadexchange.net",
}

func builtinAds() *List {
	return &List{Name: "Built-in ads", suffix: newNameSet(slices.Clone(AdDomains))}
}

func (r Rule) ListName() string {
	if r.list == nil {
		return ""
	}
	return r.list.Name
}

func (r Rule) ListSize() int {
	l := r.list
	if l == nil {
		return 0
	}
	return l.full.Len() + l.suffix.Len() + len(l.kw) + len(l.v4) + len(l.v6) + len(l.ranges4) + len(l.ports)
}
