package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/proxy"
	"github.com/dudul19/tomato-tunnel/internal/tunnel"
)

var GroupsNowFile = "/etc/tomato-tunnel/groups-now"

const (
	groupIdle     = 5 * time.Minute
	groupWait     = 15 * time.Second
	groupRetry    = 30 * time.Second
	groupRetryNet = 5 * time.Second
	groupUsed     = 10 * time.Minute
	groupLiveMax  = 3
	groupMaxDepth = 4
)

var (
	errGroupLimit = errors.New("too many accounts connected for groups")
	errGroupWait  = errors.New("account is still connecting")
	errGroupRetry = errors.New("account failed a moment ago")
)

type hopKind uint8

const (
	hopTunnel hopKind = iota
	hopDirect
	hopProfile
)

type hop struct {
	kind hopKind
	p    config.Profile
}

type gpool struct {
	p    *tunnel.Pool
	n    int
	last time.Time
}

type groupMgr struct {
	mu      sync.Mutex
	pools   map[string]*gpool
	wait    map[string]chan struct{}
	fail    map[string]time.Time
	now     map[string]string
	ping    map[string]int64
	used    map[string]time.Time
	tested  map[string]time.Time
	conns   map[string]int
	last    map[string]string
	warned  time.Time
	testing atomic.Bool
}

func newGroupMgr() *groupMgr {
	g := &groupMgr{pools: map[string]*gpool{}, wait: map[string]chan struct{}{}, fail: map[string]time.Time{},
		now: map[string]string{}, ping: map[string]int64{}, used: map[string]time.Time{}, tested: map[string]time.Time{},
		conns: map[string]int{}, last: map[string]string{}}
	g.loadNow()
	return g
}

func (g *groupMgr) loadNow() {
	m := map[string]string{}
	if b, err := os.ReadFile(GroupsNowFile); err == nil {
		json.Unmarshal(b, &m)
	}
	g.mu.Lock()
	g.now = m
	g.mu.Unlock()
}

func SaveGroupNow(group, member string) error {
	m := map[string]string{}
	if b, err := os.ReadFile(GroupsNowFile); err == nil {
		json.Unmarshal(b, &m)
	}
	if member == "" {
		delete(m, group)
	} else {
		m[group] = member
	}
	b, _ := json.Marshal(m)
	tmp := GroupsNowFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, GroupsNowFile)
}

func (d *Daemon) profileByKey(k string) (config.Profile, bool) {
	for _, p := range d.conf().Profiles {
		if ProfileKey(p) == k || p.ID == k {
			return p, true
		}
	}
	return config.Profile{}, false
}

func (d *Daemon) groupChoice(g config.Group) string {
	d.grp.mu.Lock()
	n := d.grp.now[g.Name]
	d.grp.mu.Unlock()
	for _, c := range []string{n, g.Now} {
		if c != "" && memberOf(g, c) {
			return c
		}
	}
	if len(g.Members) > 0 {
		return g.Members[0]
	}
	return config.MemberTunnel
}

func memberOf(g config.Group, m string) bool {
	for _, x := range g.Members {
		if x == m {
			return true
		}
	}
	return false
}

func (d *Daemon) memberPing(m string) int64 {
	switch {
	case m == config.MemberTunnel:
		st := d.status()
		if st.State == "connected" && st.PingMS > 0 {
			return st.PingMS
		}
		return -1
	case m == config.MemberDirect, strings.HasPrefix(m, config.MemberGroup):
		return -1
	}
	d.grp.mu.Lock()
	defer d.grp.mu.Unlock()
	if ms, ok := d.grp.ping[m]; ok && ms > 0 {
		return ms
	}
	return -1
}

func (d *Daemon) groupOrder(g config.Group) []string {
	switch g.Type {
	case "select":
		return []string{d.groupChoice(g)}
	case "fastest":
		ms := make([]string, len(g.Members))
		copy(ms, g.Members)
		pings := map[string]int64{}
		for _, m := range ms {
			pings[m] = d.memberPing(m)
		}
		sort.SliceStable(ms, func(i, j int) bool {
			a, b := pings[ms[i]], pings[ms[j]]
			if (a > 0) != (b > 0) {
				return a > 0
			}
			return a > 0 && a < b
		})
		return ms
	}
	return g.Members
}

func (d *Daemon) groupHops(g config.Group, depth int, seen map[string]bool) []hop {
	if depth > groupMaxDepth || seen[g.Name] {
		return nil
	}
	seen[g.Name] = true
	defer delete(seen, g.Name)
	var out []hop
	for _, m := range d.groupOrder(g) {
		switch {
		case m == config.MemberTunnel:
			out = append(out, hop{kind: hopTunnel})
		case m == config.MemberDirect:
			out = append(out, hop{kind: hopDirect})
		case strings.HasPrefix(m, config.MemberGroup):
			if sub, ok := d.conf().Group(strings.TrimPrefix(m, config.MemberGroup)); ok {
				d.grp.mu.Lock()
				d.grp.used[sub.Name] = time.Now()
				d.grp.mu.Unlock()
				out = append(out, d.groupHops(sub, depth+1, seen)...)
			}
		default:
			if p, ok := d.profileByKey(m); ok {
				out = append(out, hop{kind: hopProfile, p: p})
			}
		}
	}
	return out
}

func (d *Daemon) groupTouch(name string, delta int) {
	g := d.grp
	g.mu.Lock()
	g.used[name] = time.Now()
	g.conns[name] += delta
	if g.conns[name] < 0 {
		g.conns[name] = 0
	}
	g.mu.Unlock()
	d.rulesDirty.Store(true)
}

func (d *Daemon) groupUsing(name, who string) {
	g := d.grp
	g.mu.Lock()
	changed := g.last[name] != who
	g.last[name] = who
	g.mu.Unlock()
	if changed {
		d.rulesDirty.Store(true)
	}
}

func groupLabel(label, name string) string {
	if name == config.GlobalGroup {
		return label
	}
	if label == "" {
		return name
	}
	return label + " › " + name
}

type grpConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *grpConn) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}

func (c *grpConn) Raw() net.Conn {
	if r, ok := c.Conn.(proxy.Counted); ok {
		return r.Raw()
	}
	return c.Conn
}

func (c *grpConn) Counted(read, written int64) {
	if r, ok := c.Conn.(proxy.Counted); ok {
		r.Counted(read, written)
	}
}

type grpRelay struct {
	proxy.UDPRelay
	once sync.Once
	done func()
}

func (r *grpRelay) Close() {
	r.once.Do(r.done)
	r.UDPRelay.Close()
}

func (d *Daemon) groupDial(name, addr, label string) (net.Conn, error) {
	g, ok := d.conf().Group(name)
	if !ok {
		return d.dialTunnel(addr, label)
	}
	label = groupLabel(label, name)
	d.groupTouch(name, 0)
	for _, h := range d.groupHops(g, 0, map[string]bool{}) {
		var c net.Conn
		var err error
		release := func() {}
		who := ""
		switch h.kind {
		case hopTunnel:
			c, err = d.dialTunnel(addr, label)
			who = config.MemberTunnel
		case hopDirect:
			c, err = tunnel.DirectDialer(d.directIface()).Dial("tcp", addr)
			if err == nil {
				c = d.track(c, addr, "Direct", label)
			}
			who = config.MemberDirect
		case hopProfile:
			var p *tunnel.Pool
			p, release, err = d.groupPool(h.p)
			if err == nil {
				c, err = p.Dial(addr)
				if err != nil {
					release()
				} else {
					c = d.track(&grpConn{Conn: c, done: release}, addr, h.p.Name, label)
				}
			}
			who = ProfileKey(h.p)
		}
		if err != nil {
			continue
		}
		d.groupUsing(name, who)
		d.groupTouch(name, 1)
		return &grpConn{Conn: c, done: func() { d.groupTouch(name, -1) }}, nil
	}
	if g.Fail == "block" {
		d.blockedFlow("tcp", addr, label)
		return nil, errBlocked
	}
	return d.dialTunnel(addr, label)
}

func (d *Daemon) groupUDP(name string, dst *net.UDPAddr, onPacket func(src *net.UDPAddr, data []byte), label string) (proxy.UDPRelay, bool, error) {
	g, ok := d.conf().Group(name)
	if !ok {
		return d.nativeUDPFor(dst, onPacket, label)
	}
	label = groupLabel(label, name)
	d.groupTouch(name, 0)
	wrap := func(r proxy.UDPRelay, who string) proxy.UDPRelay {
		d.groupUsing(name, who)
		d.groupTouch(name, 1)
		return &grpRelay{UDPRelay: r, done: func() { d.groupTouch(name, -1) }}
	}
	for _, h := range d.groupHops(g, 0, map[string]bool{}) {
		switch h.kind {
		case hopTunnel:
			r, native, err := d.nativeUDPFor(dst, onPacket, label)
			if err != nil {
				continue
			}
			if r == nil {
				d.groupUsing(name, config.MemberTunnel)
				return nil, native, nil
			}
			return wrap(r, config.MemberTunnel), native, nil
		case hopDirect:
			if dst == nil {
				continue
			}
			r, native, err := d.directRelay(dst, onPacket, label)
			if err != nil {
				continue
			}
			return wrap(r, config.MemberDirect), native, nil
		case hopProfile:
			if r := d.groupProfileUDP(h.p, dst, onPacket, label); r != nil {
				return wrap(r, ProfileKey(h.p)), true, nil
			}
		}
	}
	if g.Fail == "block" {
		if dst != nil {
			d.blockedFlow("udp", dst.String(), label)
		}
		return nil, true, errBlocked
	}
	return d.nativeUDPFor(dst, onPacket, label)
}

func (d *Daemon) groupProfileUDP(pr config.Profile, dst *net.UDPAddr, onPacket func(src *net.UDPAddr, data []byte), label string) proxy.UDPRelay {
	if pr.Type != "xray" && pr.Type != "zivpn" && pr.UDPGW <= 0 {
		return nil
	}
	p, release, err := d.groupPool(pr)
	if err != nil {
		return nil
	}
	var fp atomic.Pointer[flow]
	counted := func(src *net.UDPAddr, data []byte) {
		if f := fp.Load(); f != nil {
			f.rx.Add(int64(len(data)))
		}
		onPacket(src, data)
	}
	var r proxy.UDPRelay
	switch {
	case p.IsXray():
		if u, err := p.XrayUDP(counted); err == nil {
			r = u
		}
	case p.IsZivpn():
		if u, err := p.ZivpnUDP(counted); err == nil {
			r = u
		}
	default:
		r = &proxy.UDPGW{Up: poolUp{p}, Log: d.log, OnPacket: counted}
	}
	if r == nil {
		release()
		return nil
	}
	f := d.flows.add("udp", "", pr.Name)
	f.rule = label
	fp.Store(f)
	tr := &trackRelay{UDPRelay: &grpRelay{UDPRelay: r, done: release}, f: f, t: &d.flows}
	f.stop.Store(func() { tr.Close() })
	return tr
}

func (d *Daemon) sharedPool(k string) *tunnel.Pool {
	if m := d.pool.Load(); m != nil && ProfileKey(m.P) == k && m.Alive() {
		return m
	}
	b := d.bal
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.pools[k]; p != nil && p.Alive() {
		return p
	}
	return nil
}

func (g *groupMgr) liveOthers() int {
	n := len(g.wait)
	for _, gp := range g.pools {
		if !gp.p.IsXray() {
			n++
		}
	}
	return n
}

func (d *Daemon) groupPool(pr config.Profile) (*tunnel.Pool, func(), error) {
	k := ProfileKey(pr)
	if p := d.sharedPool(k); p != nil {
		return p, func() {}, nil
	}
	g := d.grp
	deadline := time.Now().Add(groupWait)
	for {
		g.mu.Lock()
		if gp := g.pools[k]; gp != nil {
			if gp.p.Alive() {
				gp.n++
				gp.last = time.Now()
				g.mu.Unlock()
				var once sync.Once
				return gp.p, func() {
					once.Do(func() {
						g.mu.Lock()
						if gp.n > 0 {
							gp.n--
						}
						gp.last = time.Now()
						g.mu.Unlock()
					})
				}, nil
			}
			delete(g.pools, k)
			go gp.p.Close()
		}
		if time.Now().Before(g.fail[k]) {
			g.mu.Unlock()
			return nil, nil, errGroupRetry
		}
		if d.ipBusy.Load() {
			g.mu.Unlock()
			return nil, nil, errGroupWait
		}
		ch := g.wait[k]
		if ch == nil {
			if pr.Type != "xray" && g.liveOthers() >= groupLiveMax {
				warn := time.Since(g.warned) > time.Minute
				if warn {
					g.warned = time.Now()
				}
				g.mu.Unlock()
				if warn {
					d.log.Warnf("group", "%s not connected: %d SSH / ZiVPN accounts are already connected for groups", pr.Name, groupLiveMax)
				}
				return nil, nil, errGroupLimit
			}
			ch = make(chan struct{})
			g.wait[k] = ch
			go d.groupConnect(pr, ch)
		}
		g.mu.Unlock()
		left := time.Until(deadline)
		if left <= 0 {
			return nil, nil, errGroupWait
		}
		t := time.NewTimer(left)
		select {
		case <-ch:
			t.Stop()
		case <-t.C:
			return nil, nil, errGroupWait
		}
	}
}

func (d *Daemon) groupConnect(pr config.Profile, ch chan struct{}) {
	k := ProfileKey(pr)
	np := d.newPool(pr)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	err := np.Connect(ctx, d.conf().Main.Sessions)
	cancel()
	g := d.grp
	g.mu.Lock()
	delete(g.wait, k)
	if err != nil {
		if !d.ipBusy.Load() {
			wait := groupRetry
			if localNetErr(err) {
				wait = groupRetryNet
			}
			g.fail[k] = time.Now().Add(wait)
		}
	} else {
		delete(g.fail, k)
		g.pools[k] = &gpool{p: np, last: time.Now()}
	}
	g.mu.Unlock()
	close(ch)
	d.rulesDirty.Store(true)
	if err != nil {
		np.Close()
		d.log.Errorf("group", "%s: %v", pr.Name, err)
		return
	}
	d.log.Okf("group", "%s connected for a group", pr.Name)
}

func (d *Daemon) groupsWanted() map[string]bool {
	out := map[string]bool{}
	for _, g := range d.conf().Groups {
		for _, m := range g.Members {
			out[m] = true
		}
	}
	return out
}

func (d *Daemon) groupLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			d.groupStopAll()
			return
		case <-t.C:
		}
		d.groupReap()
		d.groupTestDue(ctx)
	}
}

func (d *Daemon) groupReap() {
	want := d.groupsWanted()
	g := d.grp
	var stop []*tunnel.Pool
	var names []string
	g.mu.Lock()
	for k, gp := range g.pools {
		idle := gp.n == 0 && time.Since(gp.last) > groupIdle
		gone := gp.n == 0 && !want[k]
		if idle || gone || !gp.p.Alive() {
			delete(g.pools, k)
			stop = append(stop, gp.p)
			if gp.p.Alive() {
				names = append(names, gp.p.P.Name)
			}
		}
	}
	g.mu.Unlock()
	for _, p := range stop {
		go p.Close()
	}
	for _, n := range names {
		d.log.Infof("group", "%s disconnected (not used by any group for %d minutes)", n, int(groupIdle/time.Minute))
	}
	if len(stop) > 0 {
		d.rulesDirty.Store(true)
	}
}

func (d *Daemon) groupStopAll() {
	g := d.grp
	g.mu.Lock()
	ps := make([]*tunnel.Pool, 0, len(g.pools))
	for k, gp := range g.pools {
		ps = append(ps, gp.p)
		delete(g.pools, k)
	}
	g.mu.Unlock()
	for _, p := range ps {
		p.Close()
	}
}

func (d *Daemon) groupTestDue(ctx context.Context) {
	if d.grp.testing.Load() {
		return
	}
	var due []config.Group
	now := time.Now()
	g := d.grp
	g.mu.Lock()
	for _, x := range d.conf().Groups {
		if x.Type != "fastest" || now.Sub(g.used[x.Name]) > groupUsed {
			continue
		}
		if now.Sub(g.tested[x.Name]) < time.Duration(x.Interval)*time.Second {
			continue
		}
		g.tested[x.Name] = now
		due = append(due, x)
	}
	g.mu.Unlock()
	if len(due) == 0 {
		return
	}
	g.testing.Store(true)
	go func() {
		defer g.testing.Store(false)
		seen := map[string]bool{}
		for _, x := range due {
			for _, m := range x.Members {
				if seen[m] {
					continue
				}
				seen[m] = true
				if p, ok := d.profileByKey(m); ok {
					ms := d.groupMeasure(ctx, p)
					g.mu.Lock()
					g.ping[m] = ms
					g.mu.Unlock()
				}
			}
		}
		d.rulesDirty.Store(true)
	}()
}

func (d *Daemon) groupMeasure(ctx context.Context, p config.Profile) int64 {
	m := d.conf().Main
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	k := ProfileKey(p)
	live := d.sharedPool(k)
	if live == nil {
		d.grp.mu.Lock()
		if gp := d.grp.pools[k]; gp != nil && gp.p.Alive() {
			live = gp.p
		}
		d.grp.mu.Unlock()
	}
	if live != nil {
		ms, err := check(cctx, live, m.CheckURL, m.UnifiedDelay)
		if err != nil {
			return -1
		}
		return ms
	}
	if p.Type == "ssh" {
		if p.UseDNS || p.Host == "" || p.Port <= 0 {
			return -1
		}
		t0 := time.Now()
		c, err := tunnel.DirectDialer(d.directIface()).DialContext(cctx, "tcp", net.JoinHostPort(p.Host, strconv.Itoa(p.Port)))
		if err != nil {
			return -1
		}
		c.Close()
		return max(1, time.Since(t0).Milliseconds())
	}
	ms, err := realDelay(cctx, m, p)
	if err != nil {
		return -1
	}
	return ms
}

func (d *Daemon) GroupSet(name, member string) error {
	g, ok := d.conf().Group(name)
	if !ok {
		return errors.New("group not found")
	}
	if g.Type != "select" {
		return errors.New("only a Select group can be changed")
	}
	if !memberOf(g, member) {
		return errors.New("not a member of this group")
	}
	if err := SaveGroupNow(name, member); err != nil {
		return err
	}
	d.grp.mu.Lock()
	d.grp.now[name] = member
	d.grp.mu.Unlock()
	d.rulesDirty.Store(true)
	d.log.Infof("group", "%s now uses %s", name, d.memberName(member))
	return nil
}

func (d *Daemon) memberName(m string) string {
	switch {
	case m == config.MemberTunnel:
		return "Tunnel"
	case m == config.MemberDirect:
		return "Direct"
	case strings.HasPrefix(m, config.MemberGroup):
		return strings.TrimPrefix(m, config.MemberGroup)
	}
	if p, ok := d.profileByKey(m); ok && p.Name != "" {
		return p.Name
	}
	return m
}

type GroupState struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Now    string `json:"now"`
	NowKey string `json:"now_key"`
	Conns  int    `json:"conns"`
	State  string `json:"state"`
	PingMS int64  `json:"ping_ms,omitempty"`
	Used   int64  `json:"used,omitempty"`
}

func (d *Daemon) nowKey(g config.Group, last string) string {
	order := d.groupOrder(g)
	switch {
	case g.Type == "select":
		return order[0]
	case last != "":
		return last
	case len(order) > 0:
		return order[0]
	}
	return ""
}

func (d *Daemon) groupNowKey(g config.Group) string {
	if d.grp == nil {
		return d.nowKey(g, "")
	}
	d.grp.mu.Lock()
	last := d.grp.last[g.Name]
	d.grp.mu.Unlock()
	return d.nowKey(g, last)
}

func (d *Daemon) groupStates() []GroupState {
	var out []GroupState
	if d.grp == nil {
		return out
	}
	for _, x := range d.conf().Groups {
		s := GroupState{Name: x.Name, Type: x.Type, State: "idle"}
		g := d.grp
		g.mu.Lock()
		s.Conns = g.conns[x.Name]
		last := g.last[x.Name]
		if u := g.used[x.Name]; !u.IsZero() {
			s.Used = u.Unix()
		}
		g.mu.Unlock()
		s.NowKey = d.nowKey(x, last)
		s.Now = d.memberName(s.NowKey)
		if s.Conns > 0 {
			s.State = "in use"
		}
		if ms := d.memberPing(s.NowKey); ms > 0 && x.Type == "fastest" {
			s.PingMS = ms
		}
		if _, ok := d.profileByKey(s.NowKey); ok {
			k := s.NowKey
			g.mu.Lock()
			_, connecting := g.wait[k]
			failed := time.Now().Before(g.fail[k])
			g.mu.Unlock()
			if connecting {
				s.State = "connecting"
			} else if failed && s.Conns == 0 {
				s.State = "failed"
			}
		}
		out = append(out, s)
	}
	return out
}

func localNetErr(err error) bool {
	if errors.Is(err, syscall.ENODEV) || errors.Is(err, syscall.ENETUNREACH) {
		return true
	}
	m := err.Error()
	return strings.Contains(m, "no such device") || strings.Contains(m, "network is unreachable")
}
