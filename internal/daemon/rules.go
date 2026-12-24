package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/rules"
)

var (
	RulesDir       = "/etc/tomato-tunnel/rulesets"
	GeoIDFile      = "/usr/share/tomato-tunnel/cidr-id.txt"
	RulesStateFile = RunDir + "/rules.json"
)

var errBlocked = errors.New("blocked by a rule")

func RulesConfig(c *config.Config) rules.Config {
	m := c.Main
	def, ok := rules.ParseAction(m.RulesDefault)
	dg := ""
	if !ok {
		def, dg = rules.Group, m.RulesDefault
	}
	sets := map[string]string{}
	for _, s := range m.RuleSets {
		sets[s.ID] = s.Name
	}
	gs := map[string]bool{}
	for _, g := range c.Groups {
		gs[g.Name] = true
	}
	return rules.Config{Enabled: m.RulesOn, Default: def, DefGroup: dg, Groups: gs, BlockDNS: m.RulesBlockDNS, Rules: m.Rules, Sets: sets, Dir: RulesDir, GeoIDFile: GeoIDFile}
}

func (d *Daemon) loadRules() {
	e := rules.New(RulesConfig(d.conf()))
	d.rset.Store(e)
	for _, s := range e.Skipped {
		d.log.Warnf("rules", "Rule skipped: %s", s)
	}
	n := 0
	for _, l := range e.Lists {
		n += l.Size()
	}
	switch m := d.conf().Main; m.Routing {
	case config.RouteDirect:
		d.log.Infof("rules", "Routing Direct: everything skips the tunnel")
	case config.RouteGlobal:
		d.log.Infof("rules", "Routing Global: everything to %s, block rules still apply", d.memberName(m.GlobalUse))
	default:
		if e.On() {
			d.log.Infof("rules", "Rules on: %d rules, %d list entries, otherwise %s", len(e.Rules()), n, e.DefaultName())
		}
	}
	d.rulesDirty.Store(true)
	debug.FreeOSMemory()
}

func (d *Daemon) ruleEngine() *rules.Engine { return d.rset.Load() }

func (d *Daemon) globalRoute() (rules.Action, string, string) {
	switch u := d.conf().Main.GlobalUse; u {
	case config.MemberTunnel:
		return rules.Tunnel, "", "Global"
	case config.MemberDirect:
		return rules.Direct, "", "Global"
	}
	return rules.Group, config.GlobalGroup, "Global"
}

func (d *Daemon) ruleFor(host string, port int) (rules.Action, string, string) {
	e := d.ruleEngine()
	routing := d.conf().Main.Routing
	if routing == config.RouteDirect {
		return rules.Direct, "", "Direct mode"
	}
	if routing == config.RouteGlobal && (e == nil || len(e.Rules()) == 0) {
		return d.globalRoute()
	}
	if !e.On() {
		return rules.Tunnel, "", ""
	}
	q := rules.Query{Port: port}
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		if a.IsLoopback() || a.IsUnspecified() {
			return rules.Tunnel, "", ""
		}
		q.IP = a
		q.Name = d.flows.nameOf(a.String())
	} else {
		q.Name = host
	}
	if routing == config.RouteGlobal {
		if ok, i := e.MatchBlock(q); ok {
			d.rulesDirty.Store(true)
			return rules.Block, "", e.Label(i)
		}
		return d.globalRoute()
	}
	act, i := e.Match(q)
	d.rulesDirty.Store(true)
	return act, e.Target(i), e.Label(i)
}

func (d *Daemon) peekRule(dst, host string) (string, string) {
	e := d.ruleEngine()
	switch m := d.conf().Main; m.Routing {
	case config.RouteDirect:
		return "Direct", "Direct mode"
	case config.RouteGlobal:
		if a, _ := d.peekRuleEngine(e, dst, host); a == rules.Block.String() {
			return d.peekRuleEngine(e, dst, host)
		}
		return d.memberName(m.GlobalUse), "Global"
	}
	return d.peekRuleEngine(e, dst, host)
}

func (d *Daemon) peekRuleEngine(e *rules.Engine, dst, host string) (string, string) {
	if !e.On() {
		return "", ""
	}
	h, p, err := net.SplitHostPort(dst)
	if err != nil {
		return "", ""
	}
	q := rules.Query{Name: host}
	q.Port, _ = strconv.Atoi(p)
	if a, err := netip.ParseAddr(h); err == nil {
		if a = a.Unmap(); a.IsLoopback() {
			return "", ""
		}
		q.IP = a
	} else if q.Name == "" {
		q.Name = h
	}
	a, i := e.Peek(q)
	if a == rules.Group {
		return e.Target(i), e.Label(i)
	}
	return a.String(), e.Label(i)
}

func (d *Daemon) ruleForAddr(addr string) (rules.Action, string, string) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return rules.Tunnel, "", ""
	}
	port, _ := strconv.Atoi(p)
	return d.ruleFor(h, port)
}

func (d *Daemon) dnsBlock(name, mac string) bool {
	e := d.ruleEngine()
	if e == nil {
		return false
	}
	b, i := e.BlockName(name)
	if b {
		d.rulesDirty.Store(true)
		d.blockedFlow("dns", strings.TrimSuffix(name, "."), e.Label(i)).mac = mac
	}
	return b
}

func (d *Daemon) blockedFlow(proto, dst, label string) *flow {
	f := d.flows.add(proto, dst, "Blocked")
	f.rule = label
	time.AfterFunc(time.Minute, func() { d.flows.remove(f) })
	return f
}

type rulesState struct {
	At      int64                 `json:"at"`
	On      bool                  `json:"on"`
	Hits    []int64               `json:"hits"`
	Rules   []string              `json:"rules"`
	Entries int                   `json:"entries"`
	Skipped []string              `json:"skipped,omitempty"`
	Sets    map[string]rules.Meta `json:"sets"`
	Groups  []GroupState          `json:"groups,omitempty"`
}

func (d *Daemon) writeRulesState(force bool) {
	if !force && !d.rulesDirty.Swap(false) {
		return
	}
	e := d.ruleEngine()
	st := rulesState{At: time.Now().Unix(), Sets: map[string]rules.Meta{}}
	if e != nil {
		st.On, st.Hits, st.Skipped = e.On(), e.Hits(), e.Skipped
		for _, r := range e.Rules() {
			st.Rules = append(st.Rules, r.String())
		}
		for _, l := range e.Lists {
			st.Entries += l.Size()
		}
	}
	for _, s := range d.conf().Main.RuleSets {
		st.Sets[s.ID] = rules.ReadMeta(RulesDir, s.ID)
	}
	st.Groups = d.groupStates()
	b, _ := json.Marshal(st)
	tmp := RulesStateFile + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, RulesStateFile)
	}
}

func RulesetClient(m config.Main) *http.Client {
	host := m.SocksListen
	if host == "0.0.0.0" || host == "" {
		host = "127.0.0.1"
	}
	socksAddr := net.JoinHostPort(host, strconv.Itoa(m.SocksPort))
	direct := &net.Dialer{Timeout: 20 * time.Second}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if m.SocksPort > 0 {
			sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			c, err := socksDial(sctx, socksAddr, addr)
			cancel()
			if err == nil {
				return c, nil
			}
		}
		return direct.DialContext(ctx, network, addr)
	}
	return &http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{
		Proxy:               nil,
		DialContext:         dial,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 20 * time.Second,
		DisableKeepAlives:   true,
	}}
}

func socksDial(ctx context.Context, socksAddr, addr string) (net.Conn, error) {
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(ps)
	if err != nil || port < 1 || port > 65535 || len(host) > 255 {
		return nil, errors.New("bad address")
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", socksAddr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		c.SetDeadline(dl)
	}
	fail := func(e error) (net.Conn, error) { c.Close(); return nil, e }
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return fail(err)
	}
	b := make([]byte, 262)
	if _, err := io.ReadFull(c, b[:2]); err != nil {
		return fail(err)
	}
	if b[0] != 5 || b[1] != 0 {
		return fail(errors.New("socks: no auth refused"))
	}
	req := []byte{5, 1, 0}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Is4() {
			a := ip.As4()
			req = append(append(req, 1), a[:]...)
		} else {
			a := ip.As16()
			req = append(append(req, 4), a[:]...)
		}
	} else {
		req = append(append(req, 3, byte(len(host))), host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return fail(err)
	}
	if _, err := io.ReadFull(c, b[:4]); err != nil {
		return fail(err)
	}
	if b[1] != 0 {
		return fail(errors.New("socks: connect failed"))
	}
	n := 0
	switch b[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err := io.ReadFull(c, b[:1]); err != nil {
			return fail(err)
		}
		n = int(b[0])
	default:
		return fail(errors.New("socks: bad reply"))
	}
	if _, err := io.ReadFull(c, b[:n+2]); err != nil {
		return fail(err)
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

func (d *Daemon) rulesetLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	first := time.After(2 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-t.C:
		}
		if d.refreshRulesets(ctx, false) {
			d.loadRules()
		}
	}
}

func (d *Daemon) refreshRulesets(ctx context.Context, all bool) bool {
	m := d.conf().Main
	if !m.RulesOn {
		return false
	}
	used := map[string]bool{}
	for _, r := range m.Rules {
		if x, err := rules.Parse(r); err == nil && x.Type == rules.TSet {
			used[x.Value] = true
		}
	}
	changed := false
	now := time.Now()
	for _, s := range m.RuleSets {
		if !used[s.ID] || s.URL == "" {
			continue
		}
		meta := rules.ReadMeta(RulesDir, s.ID)
		due := meta.Updated == 0 || meta.URL != s.URL
		if rules.IsLocal(s.URL) {
			if fi, err := os.Stat(rules.LocalPath(s.URL)); err == nil && fi.ModTime().Unix() >= meta.Updated {
				due = true
			}
			if !due && !all {
				continue
			}
		} else if !due && m.RulesetEvery > 0 && now.Sub(time.Unix(meta.Updated, 0)) > time.Duration(m.RulesetEvery)*time.Hour {
			due = true
		}
		if !all && meta.Tried > 0 && now.Sub(time.Unix(meta.Tried, 0)) < 30*time.Minute && meta.URL == s.URL {
			due = false
		}
		if !due && !all {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		nm, err := rules.Update(cctx, RulesetClient(m), RulesDir, s.ID, s.URL)
		cancel()
		if err != nil {
			d.log.Warnf("rules", "Rule-set %s: %v (keeping the old copy)", s.Name, err)
			continue
		}
		d.log.Infof("rules", "Rule-set %s updated: %d entries", s.Name, nm.Total)
		changed = true
	}
	d.rulesDirty.Store(true)
	return changed
}

type tunnelOnly struct{ d *Daemon }

func (t tunnelOnly) Dial(addr string) (net.Conn, error) { return t.d.dialTunnel(addr, "") }

func (t tunnelOnly) UDPGWPort() int { return t.d.UDPGWPort() }
