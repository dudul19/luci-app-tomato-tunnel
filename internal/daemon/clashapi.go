package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/rules"
)

var (
	ZashDir = "/usr/share/tomato-tunnel/ui"
)

const (
	groupName = "Tomato"
	modeGroup = "Mode"
)

var modes = [][2]string{{"manual", "Manual"}, {"fallback", "Fallback"}, {"auto", "Auto"}, {"balance", "Balance"}}

func modeLabel(p string) string {
	for _, m := range modes {
		if m[0] == p {
			return m[1]
		}
	}
	return "Fallback"
}

type clashAPI struct {
	d      *Daemon
	srv    *http.Server
	secret string
	devMu  sync.Mutex
	devAt  time.Time
	devCT  map[string][]string
	devMac map[string]string
	delMu  sync.Mutex
	cfgMu  sync.Mutex
	cfgAt  time.Time
	cfg    *config.Config
	pendMu sync.Mutex
	pend   string
	pendAt time.Time
}

func (a *clashAPI) profiles() []config.Profile {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if fi, err := os.Stat(a.d.cfgPath); err == nil {
		if a.cfg == nil || !fi.ModTime().Equal(a.cfgAt) {
			if c, err := config.Load(a.d.cfgPath); err == nil {
				a.cfg, a.cfgAt = c, fi.ModTime()
			}
		}
	}
	if a.cfg != nil {
		return a.cfg.Profiles
	}
	return a.d.conf().Profiles
}

func (a *clashAPI) pending(st Status) string {
	a.pendMu.Lock()
	defer a.pendMu.Unlock()
	if a.pend == "" {
		return ""
	}
	if time.Since(a.pendAt) > 45*time.Second || (st.Profile == a.pend && st.State == "connected") {
		a.pend = ""
	}
	return a.pend
}

func (a *clashAPI) setPending(key string) {
	a.pendMu.Lock()
	a.pend, a.pendAt = key, time.Now()
	a.pendMu.Unlock()
}

func (d *Daemon) startAPI() error {
	m := d.conf().Main
	if !m.APIOn {
		return nil
	}
	sec := m.APISecret
	if sec == "" {
		b := make([]byte, 12)
		rand.Read(b)
		sec = hex.EncodeToString(b)
		exec.Command("uci", "set", "tomato-tunnel.main.api_secret="+sec).Run()
		exec.Command("uci", "commit", "tomato-tunnel").Run()
	}
	a := &clashAPI{d: d, secret: sec}
	addr := net.JoinHostPort(m.APIListen, strconv.Itoa(m.APIPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	a.srv = &http.Server{Handler: a, ReadHeaderTimeout: 10 * time.Second}
	go a.srv.Serve(ln)
	d.api = a
	d.log.Infof("api", "Clash API on %s", addr)
	return nil
}

func (d *Daemon) stopAPI() {
	if d.api != nil {
		d.api.srv.Close()
		d.api = nil
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"message": msg})
}

func (a *clashAPI) authed(r *http.Request) bool {
	tok := r.URL.Query().Get("token")
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(a.secret)) == 1
}

func (a *clashAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	h.Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	p := r.URL.Path
	if p == "/ui" || strings.HasPrefix(p, "/ui/") {
		a.serveUI(w, r)
		return
	}
	if p == "/" {
		writeJSON(w, 200, map[string]string{"hello": "tomato-tunnel"})
		return
	}
	if !a.authed(r) {
		apiErr(w, 401, "Unauthorized")
		return
	}
	seg := strings.Split(strings.Trim(p, "/"), "/")
	for i := range seg {
		seg[i], _ = url.PathUnescape(seg[i])
	}
	switch seg[0] {
	case "version":
		writeJSON(w, 200, map[string]any{"version": "Tomato Tunnel " + Version, "meta": true})
	case "configs":
		if r.Method == "GET" {
			writeJSON(w, 200, a.configs())
			return
		}
		var body struct {
			Mode string `json:"mode"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if mode := strings.ToLower(body.Mode); mode != "" && mode != a.d.conf().Main.Routing {
			out, err := exec.Command(CtlPath, "routing", mode).CombinedOutput()
			if err != nil {
				apiErr(w, 400, strings.TrimSpace(string(out)))
				return
			}
			a.d.log.Infof("api", "Zashboard: routing %s", mode)
		}
		w.WriteHeader(204)
	case "proxies":
		a.proxiesRoute(w, r, seg[1:])
	case "group":
		a.groupRoute(w, r, seg[1:])
	case "providers":
		if len(seg) > 1 && seg[1] == "rules" && r.Method == "GET" && len(seg) == 2 {
			writeJSON(w, 200, map[string]any{"providers": a.ruleProviders()})
		} else if len(seg) == 3 && seg[1] == "rules" && r.Method == "PUT" {
			if out, err := exec.Command(CtlPath, "ruleset-update").CombinedOutput(); err != nil {
				apiErr(w, 400, strings.TrimSpace(string(out)))
				return
			}
			a.d.log.Infof("api", "Zashboard: rule-sets update")
			w.WriteHeader(204)
		} else if r.Method == "GET" && len(seg) == 2 {
			writeJSON(w, 200, map[string]any{"providers": map[string]any{}})
		} else {
			w.WriteHeader(204)
		}
	case "rules":
		writeJSON(w, 200, map[string]any{"rules": a.rules()})
	case "connections":
		a.connsRoute(w, r, seg[1:])
	case "traffic":
		a.stream(w, r, time.Second, func() any {
			st := a.d.status()
			return map[string]int64{"up": st.RateTX, "down": st.RateRX, "upTotal": st.TX, "downTotal": st.RX}
		})
	case "memory":
		a.stream(w, r, time.Second, func() any { return map[string]uint64{"inuse": memUse(), "oslimit": 0} })
	case "logs":
		a.logs(w, r)
	case "restart":
		go func() {
			time.Sleep(500 * time.Millisecond)
			exec.Command(CtlPath, "restart").Run()
		}()
		writeJSON(w, 200, map[string]string{"status": "ok"})
	case "upgrade":
		apiErr(w, 400, "Zashboard is updated together with Tomato Tunnel")
	case "cache", "storage", "dns":
		if r.Method == "GET" {
			apiErr(w, 404, "not supported")
		} else {
			w.WriteHeader(204)
		}
	default:
		apiErr(w, 404, "not found")
	}
}

func (a *clashAPI) serveUI(w http.ResponseWriter, r *http.Request) {
	if _, err := os.Stat(ZashDir + "/index.html"); err != nil {
		http.Error(w, "Zashboard files are missing. Reinstall Tomato Tunnel.", 404)
		return
	}
	if r.URL.Path == "/ui" {
		http.Redirect(w, r, "/ui/", http.StatusFound)
		return
	}
	rel := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/ui"))
	if strings.HasSuffix(rel, "/") || rel == "/" {
		rel = "/index.html"
	}
	file := filepath.Join(ZashDir, filepath.FromSlash(rel))
	gz := false
	st, err := os.Stat(file)
	if err != nil || st.IsDir() {
		if st2, err2 := os.Stat(file + ".gz"); err2 == nil && !st2.IsDir() {
			gz, st = true, st2
		} else {
			file, gz = filepath.Join(ZashDir, "index.html"), false
			if st, err = os.Stat(file); err != nil {
				http.NotFound(w, r)
				return
			}
		}
	}
	if !gz && filepath.Base(file) == "index.html" {
		b, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		b = bytes.Replace(b, []byte("<head>"), []byte("<head><script>"+zashAuto+"</script>"), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "", st.ModTime(), bytes.NewReader(b))
		return
	}
	name := file
	if gz {
		name += ".gz"
	}
	f, err := os.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if ct := mime.TypeByExtension(filepath.Ext(file)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if gz {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
	}
	if strings.HasPrefix(rel, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

const zashAuto = `(function(){try{var H=['backendSettings.upgradeCore','backendSettings.reloadConfigs','backendSettings.updateConfigs','backendSettings.updateGeoDatabase','backendSettings.flushDNSCache','backendSettings.flushFakeIP','backendSettings.flushSmartWeights','backendSettings.dnsQuery','backendSettings.ports','backendSettings.tunMode','backendSettings.tunStack','backendSettings.allowLan','backendSettings.checkCoreUpgrade','backendSettings.autoUpgradeCore','generalSettings.zashboardSettings.autoUpgradeDashboard'];var h={};try{h=JSON.parse(localStorage.getItem('config/hidden-settings-items')||'{}')||{}}catch(e){}H.forEach(function(k){h[k]=true});localStorage.setItem('config/hidden-settings-items',JSON.stringify(h));['config/auto-upgrade','config/check-upgrade-core','config/auto-upgrade-core'].forEach(function(k){localStorage.setItem(k,'false')})}catch(e){}try{var q=new URLSearchParams(location.search);var h2=location.hash.match(/\?.*$/);if(h2)new URLSearchParams(h2[0]).forEach(function(v,k){q.set(k,v)});var host=q.get('hostname'),sec=q.get('secret');if(!host||sec===null)return;var port=q.get('port')||location.port||'9696';var proto=q.get('protocol')||location.protocol.replace(':','');var b={type:'clash',protocol:proto,secondaryPath:q.get('secondaryPath')||'',host:host,port:port,password:sec,label:q.get('label')||'',disableUpgradeCore:true,disableTunMode:true};var l=[];try{l=JSON.parse(localStorage.getItem('setup/api-list')||'[]')||[]}catch(e){}var id='';l=l.filter(function(x){if(x&&x.host===host&&String(x.port)===String(port)&&(x.secondaryPath||'')===b.secondaryPath){if(!id)id=x.uuid;return false}return true});if(!id)id=(crypto.randomUUID?crypto.randomUUID():String(Date.now())+Math.random().toString(16).slice(2));b.uuid=id;l.push(b);localStorage.setItem('setup/api-list',JSON.stringify(l));localStorage.setItem('setup/active-uuid',id)}catch(e){}})();`

func memUse() uint64 {
	b, err := os.ReadFile("/proc/self/status")
	if err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmRSS:" {
				kb, _ := strconv.ParseUint(f[1], 10, 64)
				return kb * 1024
			}
		}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Sys
}

func (d *Daemon) status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.st
}

func (a *clashAPI) configs() map[string]any {
	m := a.d.conf().Main
	return map[string]any{
		"port": 0, "socks-port": m.SocksPort, "redir-port": m.RedirPort, "tproxy-port": 0, "mixed-port": 0,
		"allow-lan": m.SocksListen == "0.0.0.0", "bind-address": m.SocksListen, "mode": m.Routing, "mode-list": []string{config.RouteRule, config.RouteGlobal, config.RouteDirect},
		"modes": []string{config.RouteRule, config.RouteGlobal, config.RouteDirect}, "log-level": m.LogLevel, "ipv6": false,
		"tun": map[string]any{"enable": m.NetMode == "tun", "stack": "hev"},
	}
}

func protoType(p config.Profile) string {
	switch p.Type {
	case "xray":
		switch p.XProto {
		case "vless":
			return "Vless"
		case "vmess":
			return "Vmess"
		case "trojan":
			return "Trojan"
		}
		return "Xray"
	case "zivpn":
		return "Hysteria"
	}
	return "Ssh"
}

type acct struct {
	name string
	p    config.Profile
}

func (a *clashAPI) accounts() []acct {
	seen := map[string]bool{groupName: true, modeGroup: true, "GLOBAL": true, "DIRECT": true, "REJECT": true}
	for _, m := range modes {
		seen[m[1]] = true
	}
	for _, g := range a.d.conf().Groups {
		seen[g.Name] = true
	}
	var out []acct
	for _, p := range a.profiles() {
		n := strings.TrimSpace(p.Name)
		if n == "" {
			n = ProfileKey(p)
		}
		if seen[n] {
			n += " (" + ProfileKey(p) + ")"
		}
		seen[n] = true
		out = append(out, acct{n, p})
	}
	return out
}

func readLatency() LatencyReport {
	var rep LatencyReport
	if b, err := os.ReadFile(LatencyFile); err == nil {
		json.Unmarshal(b, &rep)
	}
	if rep.Results == nil {
		rep.Results = map[string]LatencyResult{}
	}
	return rep
}

func groupType(pol string) string {
	switch pol {
	case "manual":
		return "Selector"
	case "auto":
		return "URLTest"
	case "balance":
		return "LoadBalance"
	}
	return "Fallback"
}

func (a *clashAPI) proxies() map[string]any {
	d := a.d
	st := d.status()
	lat := readLatency()
	live := map[string]int64{}
	if st.State == "connected" && st.Profile != "" {
		live[st.Profile] = st.PingMS
	}
	for _, b := range st.Balance {
		if b.State == "connected" && b.Key != "" {
			live[b.Key] = b.PingMS
		}
	}
	accs := a.accounts()
	pend := a.pending(st)
	out := map[string]any{}
	var all []string
	now := ""
	for _, x := range accs {
		k := ProfileKey(x.p)
		hist := []map[string]any{}
		alive := false
		if r, ok := lat.Results[k]; ok && lat.At > 0 {
			ms := r.MS
			if ms < 0 {
				ms = 0
			}
			hist = append(hist, map[string]any{"time": time.Unix(lat.At, 0).UTC().Format(time.RFC3339), "delay": ms})
			alive = r.MS > 0
		}
		if ms, ok := live[k]; ok {
			alive = true
			if ms > 0 {
				hist = append(hist, map[string]any{"time": time.Unix(st.Updated, 0).UTC().Format(time.RFC3339), "delay": ms})
			}
		}
		if (pend == "" && k == st.Profile) || (pend != "" && k == pend) {
			now = x.name
		}
		udp := x.p.Type == "xray" || x.p.Type == "zivpn" || x.p.UDPGW > 0
		out[x.name] = map[string]any{"name": x.name, "id": k, "type": protoType(x.p), "udp": udp, "history": hist,
			"alive": alive, "extra": map[string]any{}, "all": nil, "now": "", "icon": "", "testUrl": d.conf().Main.CheckURL}
		all = append(all, x.name)
	}
	if now == "" && len(all) > 0 {
		for _, x := range accs {
			if ProfileKey(x.p) == d.conf().Main.Profile || x.p.ID == d.conf().Main.Profile {
				now = x.name
			}
		}
	}
	if all == nil {
		all = []string{}
	}
	th := vlatHist(groupName)
	if st.State == "connected" && st.PingMS > 0 {
		th = append(th, map[string]any{"time": time.Unix(st.Updated, 0).UTC().Format(time.RFC3339), "delay": st.PingMS})
	}
	out[groupName] = map[string]any{"name": groupName, "type": groupType(d.policy()), "all": all, "now": now,
		"history": th, "alive": st.State == "connected", "udp": true, "extra": map[string]any{}, "icon": "",
		"testUrl": d.conf().Main.CheckURL}
	var ml []string
	for _, m := range modes {
		ml = append(ml, m[1])
		out[m[1]] = map[string]any{"name": m[1], "type": "Mode", "history": []any{}, "alive": true, "udp": true, "extra": map[string]any{}}
	}
	out[modeGroup] = map[string]any{"name": modeGroup, "type": "Selector", "all": ml, "now": modeLabel(d.policy()),
		"history": []any{}, "alive": true, "udp": true, "extra": map[string]any{}, "icon": ""}
	names := map[string]string{config.MemberTunnel: groupName, config.MemberDirect: "DIRECT"}
	for _, x := range accs {
		names[ProfileKey(x.p)] = x.name
	}
	gl := []string{groupName}
	for _, gs := range d.groupStates() {
		g, ok := d.conf().Group(gs.Name)
		if !ok || g.Name == config.GlobalGroup {
			continue
		}
		gl = append(gl, g.Name)
		var mem []string
		for _, m := range g.Members {
			if n, ok := names[m]; ok {
				mem = append(mem, n)
			} else if strings.HasPrefix(m, config.MemberGroup) {
				mem = append(mem, strings.TrimPrefix(m, config.MemberGroup))
			}
		}
		if mem == nil {
			mem = []string{}
		}
		cur := names[gs.NowKey]
		if cur == "" {
			cur = strings.TrimPrefix(gs.NowKey, config.MemberGroup)
		}
		out[g.Name] = map[string]any{"name": g.Name, "type": userGroupType(g.Type), "all": mem, "now": cur,
			"history": vlatHist(g.Name), "alive": true, "udp": true, "extra": map[string]any{}, "icon": "", "testUrl": d.conf().Main.CheckURL,
			"hidden": d.conf().Main.Routing != config.RouteRule}
	}
	m := d.conf().Main
	if m.Routing != config.RouteRule {
		gl = []string{groupName}
		if strings.HasPrefix(m.GlobalUse, config.MemberGroup) {
			gl = append(gl, strings.TrimPrefix(m.GlobalUse, config.MemberGroup))
		}
	}
	gl = append(gl, all...)
	gnow := names[m.GlobalUse]
	if gnow == "" {
		gnow = strings.TrimPrefix(m.GlobalUse, config.MemberGroup)
	}
	out["GLOBAL"] = map[string]any{"name": "GLOBAL", "type": "Selector", "all": append(gl, "DIRECT"),
		"now": gnow, "history": vlatHist("GLOBAL"), "alive": true, "udp": true, "extra": map[string]any{}, "icon": "",
		"hidden": m.Routing != config.RouteGlobal || m.GlobalUse == config.MemberTunnel, "testUrl": m.CheckURL}
	out["DIRECT"] = map[string]any{"name": "DIRECT", "type": "Direct", "history": vlatHist("DIRECT"), "alive": true, "udp": true, "extra": map[string]any{}}
	out["REJECT"] = map[string]any{"name": "REJECT", "type": "Reject", "history": []any{}, "alive": true, "udp": true, "extra": map[string]any{}}
	return out
}

func userGroupType(t string) string {
	switch t {
	case "fastest":
		return "URLTest"
	case "fallback":
		return "Fallback"
	}
	return "Selector"
}

func (a *clashAPI) memberKey(g config.Group, name string) (string, bool) {
	for _, m := range g.Members {
		switch {
		case m == config.MemberTunnel && name == groupName, m == config.MemberDirect && name == "DIRECT":
			return m, true
		case strings.HasPrefix(m, config.MemberGroup) && strings.TrimPrefix(m, config.MemberGroup) == name:
			return m, true
		}
	}
	if p, ok := a.find(name); ok && memberOf(g, ProfileKey(p)) {
		return ProfileKey(p), true
	}
	return "", false
}

func (a *clashAPI) globalKey(name string) (string, bool) {
	switch name {
	case groupName:
		return config.MemberTunnel, true
	case "DIRECT":
		return config.MemberDirect, true
	}
	if g, ok := a.d.conf().Group(name); ok && g.Name != config.GlobalGroup {
		return config.MemberGroup + g.Name, true
	}
	if p, ok := a.find(name); ok {
		return ProfileKey(p), true
	}
	return "", false
}

func (a *clashAPI) find(name string) (config.Profile, bool) {
	for _, x := range a.accounts() {
		if x.name == name {
			return x.p, true
		}
	}
	return config.Profile{}, false
}

func (a *clashAPI) proxiesRoute(w http.ResponseWriter, r *http.Request, seg []string) {
	if len(seg) == 0 {
		writeJSON(w, 200, map[string]any{"proxies": a.proxies()})
		return
	}
	name := seg[0]
	if len(seg) == 2 && seg[1] == "delay" {
		a.delay(w, r, name)
		return
	}
	switch r.Method {
	case "GET":
		if v, ok := a.proxies()[name]; ok {
			writeJSON(w, 200, v)
		} else {
			apiErr(w, 404, "resource not found")
		}
	case "PUT":
		var body struct {
			Name string `json:"name"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if name == modeGroup {
			for _, m := range modes {
				if m[1] == body.Name {
					out, err := exec.Command(CtlPath, "policy", m[0]).CombinedOutput()
					if err != nil {
						apiErr(w, 400, strings.TrimSpace(string(out)))
						return
					}
					a.d.log.Infof("api", "Zashboard: mode %s", m[1])
					w.WriteHeader(204)
					return
				}
			}
			apiErr(w, 400, "unknown mode")
			return
		}
		if name == "GLOBAL" {
			k, ok := a.globalKey(body.Name)
			if !ok {
				apiErr(w, 400, "proxy not found")
				return
			}
			out, err := exec.Command(CtlPath, "global-use", k).CombinedOutput()
			if err != nil {
				apiErr(w, 400, strings.TrimSpace(string(out)))
				return
			}
			a.d.log.Infof("api", "Zashboard: Global uses %s", body.Name)
			w.WriteHeader(204)
			return
		}
		if g, ok := a.d.conf().Group(name); ok {
			k, ok := a.memberKey(g, body.Name)
			if !ok {
				apiErr(w, 400, "proxy not found")
				return
			}
			if err := a.d.GroupSet(g.Name, k); err != nil {
				apiErr(w, 400, err.Error())
				return
			}
			w.WriteHeader(204)
			return
		}
		if name != groupName {
			w.WriteHeader(204)
			return
		}
		p, ok := a.find(body.Name)
		if !ok {
			apiErr(w, 400, "proxy not found")
			return
		}
		out, err := exec.Command(CtlPath, "switch", ProfileKey(p)).CombinedOutput()
		if err != nil {
			apiErr(w, 400, strings.TrimSpace(string(out)))
			return
		}
		a.setPending(ProfileKey(p))
		a.d.log.Infof("api", "Zashboard: switch to %s", p.Name)
		w.WriteHeader(204)
	default:
		w.WriteHeader(204)
	}
}

func (a *clashAPI) measure(ctx context.Context, ps []config.Profile, testURL string, timeout time.Duration) LatencyReport {
	m := a.d.conf().Main
	if testURL != "" {
		if u, err := url.Parse(testURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			m.CheckURL = testURL
		}
	}
	rep := Measure(ctx, m, ps, timeout)
	a.delMu.Lock()
	old := readLatency()
	for k, v := range rep.Results {
		old.Results[k] = v
	}
	old.At = rep.At
	SaveLatency(old)
	a.delMu.Unlock()
	return rep
}

func timeoutParam(r *http.Request) time.Duration {
	ms, _ := strconv.Atoi(r.URL.Query().Get("timeout"))
	if ms < 1000 {
		ms = 5000
	}
	if ms > 30000 {
		ms = 30000
	}
	return time.Duration(ms) * time.Millisecond
}

func (a *clashAPI) delay(w http.ResponseWriter, r *http.Request, name string) {
	if name == groupName || name == "GLOBAL" {
		a.groupDelay(w, r)
		return
	}
	if name == "DIRECT" {
		a.virtualDelay(w, r, config.MemberDirect, "DIRECT")
		return
	}
	if g, ok := a.d.conf().Group(name); ok {
		a.virtualDelay(w, r, config.MemberGroup+g.Name, g.Name)
		return
	}
	if name == "REJECT" || name == modeGroup || modeLabel(strings.ToLower(name)) == name {
		apiErr(w, 400, "not testable")
		return
	}
	p, ok := a.find(name)
	if !ok {
		apiErr(w, 404, "resource not found")
		return
	}
	to := timeoutParam(r)
	rep := a.measure(r.Context(), []config.Profile{p}, r.URL.Query().Get("url"), to+20*time.Second)
	res := rep.Results[ProfileKey(p)]
	if res.MS <= 0 {
		msg := res.Error
		if msg == "" {
			msg = "Timeout"
		}
		apiErr(w, 504, msg)
		return
	}
	writeJSON(w, 200, map[string]int64{"delay": res.MS})
}

func (a *clashAPI) groupDelay(w http.ResponseWriter, r *http.Request) {
	accs := a.accounts()
	var ps []config.Profile
	for _, x := range accs {
		ps = append(ps, x.p)
	}
	rep := a.measure(r.Context(), ps, r.URL.Query().Get("url"), timeoutParam(r)+20*time.Second)
	out := map[string]int64{}
	for _, x := range accs {
		if res, ok := rep.Results[ProfileKey(x.p)]; ok && res.MS > 0 {
			out[x.name] = res.MS
		}
	}
	writeJSON(w, 200, out)
}

func (a *clashAPI) groupRoute(w http.ResponseWriter, r *http.Request, seg []string) {
	px := a.proxies()
	if len(seg) == 0 {
		list := []any{px[groupName], px[modeGroup]}
		for _, g := range a.d.conf().Groups {
			if v, ok := px[g.Name]; ok {
				list = append(list, v)
			}
		}
		writeJSON(w, 200, map[string]any{"proxies": append(list, px["GLOBAL"])})
		return
	}
	if len(seg) == 2 && seg[1] == "delay" {
		if seg[0] == groupName || seg[0] == "GLOBAL" {
			a.groupDelay(w, r)
		} else if g, ok := a.d.conf().Group(seg[0]); ok {
			a.userGroupDelay(w, r, g)
		} else {
			writeJSON(w, 200, map[string]int64{})
		}
		return
	}
	_, user := a.d.conf().Group(seg[0])
	if v, ok := px[seg[0]]; ok && (user || seg[0] == groupName || seg[0] == modeGroup || seg[0] == "GLOBAL") {
		writeJSON(w, 200, v)
		return
	}
	apiErr(w, 404, "resource not found")
}

func actProxy(act rules.Action) string {
	switch act {
	case rules.Direct:
		return "DIRECT"
	case rules.Block:
		return "REJECT"
	}
	return groupName
}

func (a *clashAPI) rules() []map[string]any {
	out := []map[string]any{}
	e := a.d.ruleEngine()
	if e == nil {
		return out
	}
	rs := e.Rules()
	routing := a.d.conf().Main.Routing
	if routing == config.RouteDirect {
		return append(out, map[string]any{"type": "Match", "payload": "", "proxy": "DIRECT", "size": -1, "index": 0})
	}
	for i, r := range rs {
		if routing == config.RouteGlobal && r.Action != rules.Block {
			continue
		}
		typ, payload, size := r.Type, r.Value, -1
		if typ == rules.TSet {
			typ = "RuleSet"
			if n := r.ListName(); n != "" {
				payload = n
			}
			size = r.ListSize()
		}
		px := actProxy(r.Action)
		if r.Action == rules.Group {
			px = r.Target
		}
		out = append(out, map[string]any{"type": typ, "payload": payload, "proxy": px, "size": size, "index": i})
	}
	px := actProxy(e.Default())
	if e.Default() == rules.Group {
		px = e.DefaultName()
	}
	if routing == config.RouteGlobal {
		px = "GLOBAL"
		if a.d.conf().Main.GlobalUse == config.MemberTunnel {
			px = groupName
		}
	}
	out = append(out, map[string]any{"type": "Match", "payload": "", "proxy": px, "size": -1, "index": len(rs)})
	return out
}

func (a *clashAPI) ruleProviders() map[string]any {
	out := map[string]any{}
	e := a.d.ruleEngine()
	if e == nil {
		return out
	}
	routing := a.d.conf().Main.Routing
	if routing == config.RouteDirect {
		return out
	}
	for _, r := range e.Rules() {
		if r.Type != rules.TSet || r.ListName() == "" || (routing == config.RouteGlobal && r.Action != rules.Block) {
			continue
		}
		n := r.ListName()
		out[n] = map[string]any{"name": n, "behavior": "Classical", "format": "YamlRule", "ruleCount": r.ListSize(),
			"type": "Rule", "vehicleType": "HTTP", "updatedAt": time.Now().UTC().Format(time.RFC3339)}
	}
	return out
}

func (a *clashAPI) devices() (map[string][]string, map[string]string, map[string]string) {
	a.devMu.Lock()
	defer a.devMu.Unlock()
	leases, macs := leaseNames()
	if time.Since(a.devAt) > 5*time.Second || a.devCT == nil {
		a.devCT = conntrack()
		a.devAt = time.Now()
	}
	return a.devCT, leases, macs
}

func (a *clashAPI) connections() map[string]any {
	t := &a.d.flows
	now := time.Now()
	ct, leases, macs := a.devices()
	type row struct {
		f        *flow
		dst, hst string
		rx, tx   int64
	}
	var rows []row
	t.mu.Lock()
	for _, f := range t.m {
		dst, _ := f.dst.Load().(string)
		r := row{f: f, dst: dst, rx: f.rx.Load(), tx: f.tx.Load()}
		if h, _, err := net.SplitHostPort(dst); err == nil {
			if e, ok := t.names[h]; ok && now.Before(e.exp) {
				r.hst = e.name
			}
		}
		rows = append(rows, r)
	}
	t.mu.Unlock()
	st := a.d.status()
	conns := make([]any, 0, len(rows))
	for _, r := range rows {
		f := r.f
		dh, dp, _ := net.SplitHostPort(r.dst)
		if r.dst == "UDPGW" {
			dh, dp = "", ""
		}
		src := ""
		if l := ct[f.proto+" "+r.dst]; len(l) > 0 {
			src = l[0]
		} else if f.mac != "" {
			src = macs[f.mac]
		}
		chain := f.account
		rule, payload := "Match", ""
		switch {
		case f.account == "Direct":
			chain = "DIRECT"
		case f.account == "Blocked":
			chain = "REJECT"
		}
		if f.rule != "" {
			rule, payload = "Rule", f.rule
		}
		chains := []string{chain}
		if chain != "DIRECT" && chain != "REJECT" {
			chains = []string{chain, groupName}
		}
		netw := f.proto
		if netw == "dns" {
			netw = "udp"
		}
		conns = append(conns, map[string]any{
			"id": strconv.FormatUint(f.id, 10), "upload": r.tx, "download": r.rx,
			"start": f.start.UTC().Format(time.RFC3339Nano), "chains": chains, "rule": rule, "rulePayload": payload,
			"metadata": map[string]any{"network": netw, "type": "Tun", "sourceIP": src, "sourcePort": "",
				"destinationIP": dh, "destinationPort": dp, "host": r.hst, "dnsMode": "normal", "process": leases[src],
				"processPath": "", "specialProxy": "", "inboundName": "tun", "sniffHost": ""},
		})
	}
	return map[string]any{"downloadTotal": st.RX, "uploadTotal": st.TX, "connections": conns, "memory": memUse()}
}

func (a *clashAPI) connsRoute(w http.ResponseWriter, r *http.Request, seg []string) {
	switch r.Method {
	case "DELETE":
		t := &a.d.flows
		var stops []func()
		t.mu.Lock()
		for id, f := range t.m {
			if len(seg) > 0 && strconv.FormatUint(id, 10) != seg[0] {
				continue
			}
			if fn, ok := f.stop.Load().(func()); ok {
				stops = append(stops, fn)
			}
		}
		t.mu.Unlock()
		for _, fn := range stops {
			fn()
		}
		w.WriteHeader(204)
	default:
		iv := time.Second
		if v, _ := strconv.Atoi(r.URL.Query().Get("interval")); v >= 250 {
			iv = time.Duration(v) * time.Millisecond
		}
		a.stream(w, r, iv, func() any { return a.connections() })
	}
}

func (a *clashAPI) stream(w http.ResponseWriter, r *http.Request, every time.Duration, get func() any) {
	if !isWS(r) {
		if r.URL.Path == "/connections" {
			writeJSON(w, 200, get())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fl, _ := w.(http.Flusher)
		enc := json.NewEncoder(w)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if enc.Encode(get()) != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-t.C:
			}
		}
	}
	ws, err := wsAccept(w, r)
	if err != nil {
		return
	}
	defer ws.Close()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		b, _ := json.Marshal(get())
		if ws.Text(b) != nil {
			return
		}
		select {
		case <-ws.Done():
			return
		case <-t.C:
		}
	}
}

var logRank = map[string]int{"debug": 0, "info": 1, "warning": 2, "error": 3, "silent": 4}

func (a *clashAPI) logs(w http.ResponseWriter, r *http.Request) {
	min := logRank[r.URL.Query().Get("level")]
	ch, cancel := a.d.log.Subscribe()
	defer cancel()
	var out func([]byte) error
	var done <-chan struct{}
	if isWS(r) {
		ws, err := wsAccept(w, r)
		if err != nil {
			return
		}
		defer ws.Close()
		out, done = ws.Text, ws.Done()
	} else {
		w.Header().Set("Content-Type", "application/json")
		fl, _ := w.(http.Flusher)
		out = func(b []byte) error {
			if _, err := w.Write(append(b, '\n')); err != nil {
				return err
			}
			if fl != nil {
				fl.Flush()
			}
			return nil
		}
		done = r.Context().Done()
	}
	for _, l := range a.d.log.Lines() {
		lv := "info"
		switch {
		case strings.Contains(l, " ERR "):
			lv = "error"
		case strings.Contains(l, " WRN "):
			lv = "warning"
		case strings.Contains(l, " DBG "):
			lv = "debug"
		}
		if logRank[lv] < min {
			continue
		}
		txt := l
		if len(txt) > 10 {
			txt = strings.TrimSpace(txt[10:])
		}
		b, _ := json.Marshal(map[string]string{"type": lv, "payload": txt})
		if out(b) != nil {
			return
		}
	}
	for {
		select {
		case <-done:
			return
		case l := <-ch:
			if logRank[l.Level] < min {
				continue
			}
			b, _ := json.Marshal(map[string]string{"type": l.Level, "payload": l.Text})
			if out(b) != nil {
				return
			}
		}
	}
}
