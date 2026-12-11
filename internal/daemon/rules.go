package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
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

func RulesConfig(m config.Main) rules.Config {
	def, _ := rules.ParseAction(m.RulesDefault)
	sets := map[string]string{}
	for _, s := range m.RuleSets {
		sets[s.ID] = s.Name
	}
	return rules.Config{Enabled: m.RulesOn, Default: def, BlockDNS: m.RulesBlockDNS, Rules: m.Rules, Sets: sets, Dir: RulesDir, GeoIDFile: GeoIDFile}
}

func (d *Daemon) loadRules() {
	e := rules.New(RulesConfig(d.conf().Main))
	d.rset.Store(e)
	for _, s := range e.Skipped {
		d.log.Warnf("rules", "Rule skipped: %s", s)
	}
	if e.On() {
		n := 0
		for _, l := range e.Lists {
			n += l.Size()
		}
		d.log.Infof("rules", "Rules on: %d rules, %d list entries, otherwise %s", len(e.Rules()), n, e.Default())
	}
	d.rulesDirty.Store(true)
}

func (d *Daemon) ruleEngine() *rules.Engine { return d.rset.Load() }

func (d *Daemon) ruleFor(host string, port int) (rules.Action, string) {
	e := d.ruleEngine()
	if !e.On() {
		return rules.Tunnel, ""
	}
	q := rules.Query{Port: port}
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		if a.IsLoopback() || a.IsUnspecified() {
			return rules.Tunnel, ""
		}
		q.IP = a
		q.Name = d.flows.nameOf(a.String())
	} else {
		q.Name = host
	}
	act, i := e.Match(q)
	d.rulesDirty.Store(true)
	return act, e.Label(i)
}

func (d *Daemon) peekRule(dst, host string) (string, string) {
	e := d.ruleEngine()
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
	return a.String(), e.Label(i)
}

func (d *Daemon) ruleForAddr(addr string) (rules.Action, string) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return rules.Tunnel, ""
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
	b, _ := json.Marshal(st)
	tmp := RulesStateFile + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		os.Rename(tmp, RulesStateFile)
	}
}

func RulesetClient() *http.Client {
	return &http.Client{Timeout: 90 * time.Second}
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
		nm, err := rules.Update(cctx, RulesetClient(), RulesDir, s.ID, s.URL)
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
