package daemon

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/tunnel"
)

type vlat struct {
	ms int64
	at time.Time
}

var (
	vlatMu sync.Mutex
	vlats  = map[string]vlat{}
)

func setVlat(name string, ms int64) {
	vlatMu.Lock()
	vlats[name] = vlat{ms, time.Now()}
	vlatMu.Unlock()
}

func vlatHist(name string) []map[string]any {
	vlatMu.Lock()
	v, ok := vlats[name]
	vlatMu.Unlock()
	if !ok || time.Since(v.at) > 30*time.Minute {
		return []map[string]any{}
	}
	ms := v.ms
	if ms < 0 {
		ms = 0
	}
	return []map[string]any{{"time": v.at.UTC().Format(time.RFC3339), "delay": ms}}
}

func (a *clashAPI) testURL(r *http.Request) string {
	if u, err := url.Parse(r.URL.Query().Get("url")); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		return u.String()
	}
	return a.d.conf().Main.CheckURL
}

func (a *clashAPI) directDelay(ctx context.Context, testURL string, timeout time.Duration) int64 {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dl := tunnel.DirectDialer(a.d.directIface())
	tr := &http.Transport{
		DialContext:       func(ctx context.Context, n, addr string) (net.Conn, error) { return dl.DialContext(ctx, n, addr) },
		DisableKeepAlives: !a.d.conf().Main.UnifiedDelay,
	}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func() (int64, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, testURL, nil)
		if err != nil {
			return -1, err
		}
		t := time.Now()
		res, err := cl.Do(req)
		if err != nil {
			return -1, err
		}
		res.Body.Close()
		ms := time.Since(t).Milliseconds()
		if ms < 1 {
			ms = 1
		}
		return ms, nil
	}
	ms, err := get()
	if err == nil && a.d.conf().Main.UnifiedDelay {
		ms, err = get()
	}
	if err != nil {
		return -1
	}
	return ms
}

func (a *clashAPI) memberDelays(ctx context.Context, keys []string, testURL string, timeout time.Duration) map[string]int64 {
	out := map[string]int64{}
	var ps []config.Profile
	seen := map[string]bool{}
	var walk func(k string, depth int)
	walk = func(k string, depth int) {
		if seen[k] || depth > groupMaxDepth {
			return
		}
		seen[k] = true
		switch {
		case k == config.MemberDirect, k == config.MemberTunnel:
		case strings.HasPrefix(k, config.MemberGroup):
			if g, ok := a.d.conf().Group(strings.TrimPrefix(k, config.MemberGroup)); ok {
				walk(a.d.groupNowKey(g), depth+1)
			}
		default:
			if p, ok := a.d.profileByKey(k); ok {
				ps = append(ps, p)
			}
		}
	}
	for _, k := range keys {
		walk(k, 0)
	}
	var wg sync.WaitGroup
	if seen[config.MemberDirect] {
		wg.Add(1)
		go func() { defer wg.Done(); out[config.MemberDirect] = a.directDelay(ctx, testURL, timeout) }()
	}
	var rep LatencyReport
	if len(ps) > 0 {
		wg.Add(1)
		go func() { defer wg.Done(); rep = a.measure(ctx, ps, testURL, timeout+20*time.Second) }()
	}
	wg.Wait()
	for _, p := range ps {
		ms := rep.Results[ProfileKey(p)].MS
		if ms <= 0 {
			ms = -1
		}
		out[ProfileKey(p)] = ms
	}
	if seen[config.MemberTunnel] {
		st := a.d.status()
		ms := int64(-1)
		if st.State == "connected" {
			if v, ok := out[st.Profile]; ok && v > 0 {
				ms = v
			} else if st.PingMS > 0 {
				ms = st.PingMS
			}
		}
		out[config.MemberTunnel] = ms
	}
	var res func(k string, depth int) int64
	res = func(k string, depth int) int64 {
		if v, ok := out[k]; ok {
			return v
		}
		if strings.HasPrefix(k, config.MemberGroup) && depth <= groupMaxDepth {
			if g, ok := a.d.conf().Group(strings.TrimPrefix(k, config.MemberGroup)); ok {
				v := res(a.d.groupNowKey(g), depth+1)
				out[k] = v
				return v
			}
		}
		return -1
	}
	for _, k := range keys {
		res(k, 0)
	}
	return out
}

func (a *clashAPI) keyName(k string) string {
	switch {
	case k == config.MemberTunnel:
		return groupName
	case k == config.MemberDirect:
		return "DIRECT"
	case strings.HasPrefix(k, config.MemberGroup):
		return strings.TrimPrefix(k, config.MemberGroup)
	}
	for _, x := range a.accounts() {
		if ProfileKey(x.p) == k {
			return x.name
		}
	}
	return k
}

func (a *clashAPI) userGroupDelay(w http.ResponseWriter, r *http.Request, g config.Group) {
	got := a.memberDelays(r.Context(), g.Members, a.testURL(r), timeoutParam(r))
	out := map[string]int64{}
	for _, k := range g.Members {
		ms := got[k]
		name := a.keyName(k)
		if k == config.MemberDirect || k == config.MemberTunnel || strings.HasPrefix(k, config.MemberGroup) {
			setVlat(name, ms)
		}
		if ms > 0 {
			out[name] = ms
		}
	}
	setVlat(g.Name, got[a.d.groupNowKey(g)])
	writeJSON(w, 200, out)
}

func (a *clashAPI) virtualDelay(w http.ResponseWriter, r *http.Request, key, name string) {
	ms := a.memberDelays(r.Context(), []string{key}, a.testURL(r), timeoutParam(r))[key]
	setVlat(name, ms)
	if ms <= 0 {
		apiErr(w, 504, "Timeout")
		return
	}
	writeJSON(w, 200, map[string]int64{"delay": ms})
}
