package daemon

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/tunnel"
)

var (
	SitesFile = RunDir + "/sites.json"
	SitesWant = RunDir + "/sites.want"
	SitesSeen = RunDir + "/sites.seen"
)

const (
	siteEvery   = 5 * time.Minute
	siteViewing = 90 * time.Second
	siteTimeout = 8 * time.Second
)

var siteList = []struct{ Name, URL string }{
	{"Google", "https://www.google.com/generate_204"},
	{"YouTube", "https://www.youtube.com/generate_204"},
	{"WhatsApp", "https://web.whatsapp.com/"},
	{"Instagram", "https://www.instagram.com/"},
	{"TikTok", "https://www.tiktok.com/"},
	{"Netflix", "https://www.netflix.com/"},
}

type siteResult struct {
	Name string `json:"name"`
	MS   int64  `json:"ms"`
	Err  string `json:"err,omitempty"`
}

type siteReport struct {
	At      int64        `json:"at"`
	Account string       `json:"account,omitempty"`
	Sites   []siteResult `json:"sites"`
}

func mtime(path string) time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

func (d *Daemon) sitesLoop(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var last, want time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		w := mtime(SitesWant)
		asked := w.After(want)
		viewing := time.Since(mtime(SitesSeen)) < siteViewing
		if !asked && (!viewing || time.Since(last) < siteEvery) {
			continue
		}
		pool := d.pool.Load()
		if pool == nil || !pool.Alive() {
			if asked {
				want = w
				writeSites(siteReport{At: time.Now().Unix()})
			}
			continue
		}
		want, last = w, time.Now()
		writeSites(checkSites(ctx, pool, d.conf().Main.UnifiedDelay))
	}
}

func checkSites(ctx context.Context, pool *tunnel.Pool, unified bool) siteReport {
	rep := siteReport{At: time.Now().Unix(), Account: pool.P.Name, Sites: make([]siteResult, len(siteList))}
	var wg sync.WaitGroup
	for i, s := range siteList {
		wg.Add(1)
		go func(i int, name, url string) {
			defer wg.Done()
			ms, err := siteProbe(ctx, pool, url, unified)
			r := siteResult{Name: name, MS: ms}
			if err != nil {
				r.MS, r.Err = -1, shortErr(err)
			}
			rep.Sites[i] = r
		}(i, s.Name, s.URL)
	}
	wg.Wait()
	return rep
}

func siteProbe(ctx context.Context, pool *tunnel.Pool, url string, unified bool) (int64, error) {
	tr := &http.Transport{
		DialContext:         func(_ context.Context, _, addr string) (net.Conn, error) { return pool.Dial(addr) },
		MaxIdleConnsPerHost: 1,
	}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: siteTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	head := func() (int64, error) {
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, "HEAD", url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := cl.Do(req)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return time.Since(start).Milliseconds(), nil
	}
	ms, err := head()
	if err != nil || !unified {
		return ms, err
	}
	if ms2, err2 := head(); err2 == nil {
		return ms2, nil
	}
	return ms, nil
}

func writeSites(rep siteReport) {
	b, _ := json.Marshal(rep)
	tmp := SitesFile + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, SitesFile)
	}
}
