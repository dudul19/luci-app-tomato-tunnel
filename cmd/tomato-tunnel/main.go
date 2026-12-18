package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/bot"
	"github.com/dudul19/tomato-tunnel/internal/changeip"
	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/daemon"
	"github.com/dudul19/tomato-tunnel/internal/logx"
	"github.com/dudul19/tomato-tunnel/internal/tunnel"
	"github.com/dudul19/tomato-tunnel/internal/update"
)

var version = "dev"

func usage() {
	fmt.Fprintf(os.Stderr, `Tomato Tunnel %s — SSH, ZiVPN and Xray tunnel for OpenWrt · made by @dudulrealnofek

usage:
  tomato-tunnel run [-c config] [-f]     run the tunnel (procd starts this)
  tomato-tunnel test <profile> [-c ..]   connect once, print JSON, disconnect
  tomato-tunnel latency [-c ..]          test every profile, print JSON
  tomato-tunnel changeip                 change the WAN IP now (Settings › Change IP)
  tomato-tunnel changeip-detect          list AT ports, ModemManager modems, ADB phones
  tomato-tunnel update check             check GitHub for a newer release (JSON)
  tomato-tunnel update install           download, verify and install it
  tomato-tunnel rules-check <site|ip>    which rule catches a site (JSON)
  tomato-tunnel ruleset-test <url>       download a rule-set and count it (JSON)
  tomato-tunnel ruleset-update [id|all]  download rule-sets now
  tomato-tunnel bot                      run the Telegram bot (Settings › Telegram)
  tomato-tunnel bot-pair                 make a 6-digit pairing code (valid 5 minutes)
  tomato-tunnel version
`, version)
	os.Exit(2)
}

// selfGID is the group every tomato-tunnel process runs with. net.sh sends
// the router's own traffic through the tunnel except sockets of this group,
// so the tunnel's connections to the server, the bot and account tests stay
// direct (same idea as OpenClash, whose core runs as nogroup).
const selfGID = 65534

func main() {
	daemon.Version = version
	tuneMemory()
	if os.Getuid() == 0 && os.Getgid() != selfGID {
		syscall.Setgid(selfGID)
	}
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "run":
		fs := flag.NewFlagSet("run", flag.ExitOnError)
		cfg := fs.String("c", config.DefaultPath, "config file")
		fg := fs.Bool("f", false, "also print the log to stderr")
		fs.Parse(os.Args[2:])
		if err := daemon.Run(*cfg, *fg); err != nil {
			os.Exit(1)
		}
	case "test":
		fs := flag.NewFlagSet("test", flag.ExitOnError)
		cfg := fs.String("c", config.DefaultPath, "config file")
		if len(os.Args) < 3 {
			usage()
		}
		id := os.Args[2]
		fs.Parse(os.Args[3:])
		os.Exit(test(*cfg, id))
	case "latency":
		fs := flag.NewFlagSet("latency", flag.ExitOnError)
		cfg := fs.String("c", config.DefaultPath, "config file")
		fs.Parse(os.Args[2:])
		c, err := config.Load(*cfg)
		if err != nil {
			fmt.Printf("{\"error\":%q}\n", err.Error())
			os.Exit(1)
		}
		rep := daemon.Measure(context.Background(), c.Main, c.Profiles, 30*time.Second)
		daemon.SaveLatency(rep)
		b, _ := json.Marshal(rep)
		fmt.Println(string(b))
	case "changeip":
		cfg, err := config.Load(config.DefaultPath)
		if err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		log := logx.New(daemon.LogFile, 1000, true)
		m := cfg.Main.IP
		if len(cfg.Main.Modems) > 0 {
			m = cfg.Main.Modems[0]
		}
		if len(os.Args) > 2 && os.Args[2] != "auto" && os.Args[2] != "all" {
			x, ok := cfg.Main.Modem(os.Args[2])
			if !ok {
				fmt.Println("error: unknown modem", os.Args[2])
				os.Exit(1)
			}
			m = x
		}
		r := changeip.Run(context.Background(), m, cfg.Main.WanIface, log)
		b, _ := json.Marshal(r)
		fmt.Println(string(b))
		if !r.OK {
			os.Exit(1)
		}
	case "rules-check":
		os.Exit(rulesCheck(os.Args[2:]))
	case "ruleset-test":
		os.Exit(rulesetTest(os.Args[2:]))
	case "ruleset-update":
		os.Exit(rulesetUpdate(os.Args[2:]))
	case "rules-state":
		os.Exit(rulesState())
	case "ruleset-prune":
		os.Exit(rulesetPrune())
	case "changeip-detect":
		out := map[string]any{"at": changeip.DetectAT()}
		if m, err := changeip.MMModems(); err == nil {
			out["mm"] = m
		} else {
			out["mm_error"] = err.Error()
		}
		if a, err := changeip.ADBDevices(); err == nil {
			out["adb"] = a
		} else {
			out["adb_error"] = err.Error()
		}
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
	case "update":
		if len(os.Args) < 3 {
			usage()
		}
		os.Exit(doUpdate(os.Args[2]))
	case "bot":
		if err := bot.Run(config.DefaultPath, version); err != nil {
			fmt.Fprintln(os.Stderr, "bot:", err)
			os.Exit(1)
		}
	case "bot-pair":
		code, err := bot.NewPairCode()
		if err != nil {
			fmt.Println("error:", err)
			os.Exit(1)
		}
		fmt.Println(code)
	case "schedule-sync":
		os.Exit(scheduleSync())
	case "schedule-state":
		c, err := config.Load(config.DefaultPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(config.TunnelWanted(c, time.Now()))
	case "version", "-v", "--version":
		fmt.Println(version)
	default:
		usage()
	}
}

type testResult struct {
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
	Banner  string   `json:"banner,omitempty"`
	Kex     string   `json:"kex,omitempty"`
	Cipher  string   `json:"cipher,omitempty"`
	Legacy  bool     `json:"legacy"`
	MS      int64    `json:"ms"`
	CheckMS int64    `json:"check_ms,omitempty"`
	Log     []string `json:"log"`
}

func test(cfgPath, id string) int {
	res := testResult{}
	out := func() int {
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
		if res.OK {
			return 0
		}
		return 1
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		res.Error = err.Error()
		return out()
	}
	p, ok := cfg.Find(id)
	if !ok {
		res.Error = "profile not found: " + id
		return out()
	}
	if err := p.Validate(); err != nil {
		res.Error = err.Error()
		return out()
	}
	logPath := daemon.RunDir + "/test.log"
	os.MkdirAll(daemon.RunDir, 0700)
	os.Remove(logPath)
	log := logx.New(logPath, 100, false)
	log.SetLevel("debug")
	start := time.Now()
	pool := tunnel.NewPool(p, cfg.Main.SSHCompat, cfg.Main.WanIface, log)
	pool.X = daemon.XrayOpts(cfg.Main)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	err = pool.Connect(ctx, 1)
	cancel()
	res.MS = time.Since(start).Milliseconds()
	if err == nil {
		res.OK = true
		res.Banner, res.Kex, res.Cipher, res.Legacy = pool.Info.Banner, pool.Info.Kex, pool.Info.Cipher, pool.Info.Legacy
		t := time.Now()
		tr := &http.Transport{DialContext: func(ctx context.Context, _, a string) (net.Conn, error) { return pool.Dial(a) }, DisableKeepAlives: true}
		cl := &http.Client{Transport: tr, Timeout: 10 * time.Second}
		if resp, err := cl.Get(cfg.Main.CheckURL); err == nil {
			resp.Body.Close()
			res.CheckMS = time.Since(t).Milliseconds()
		} else {
			res.Error = "connected, but the check URL failed through the tunnel: " + err.Error()
		}
	} else {
		res.Error = err.Error()
	}
	pool.Close()
	if b, err := os.ReadFile(logPath); err == nil {
		for _, l := range splitLines(string(b)) {
			res.Log = append(res.Log, l)
		}
	}
	return out()
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func tunnelState() (string, bool) {
	b, err := os.ReadFile(daemon.StatusFile)
	if err != nil {
		return "", false
	}
	var st daemon.Status
	if json.Unmarshal(b, &st) != nil || time.Now().Unix()-st.Updated >= 10 {
		return "", false
	}
	return st.State, true
}

var tunnelWait = 60 * time.Second

func updateClient(cfg *config.Config, w io.Writer) (*http.Client, bool) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	cl := &http.Client{Transport: tr, Timeout: 5 * time.Minute}
	state, live := tunnelState()
	if live && state != "connected" && state != "stopped" && w != io.Discard {
		fmt.Fprintf(w, "waiting for the tunnel to connect (up to %d s)\n", int(tunnelWait.Seconds()))
		for end := time.Now().Add(tunnelWait); time.Now().Before(end); {
			time.Sleep(2 * time.Second)
			if state, live = tunnelState(); !live || state == "connected" || state == "stopped" {
				break
			}
		}
	}
	if live && state == "connected" {
		host := cfg.Main.SocksListen
		if host == "0.0.0.0" || host == "" {
			host = "127.0.0.1"
		}
		u, _ := url.Parse("socks5://" + net.JoinHostPort(host, strconv.Itoa(cfg.Main.SocksPort)))
		tr.Proxy = http.ProxyURL(u)
		fmt.Fprintln(w, "downloading through the tunnel")
		return cl, true
	}
	fmt.Fprintln(w, "the tunnel is not connected, trying the direct internet connection")
	return cl, false
}

func explainNet(err error, viaTunnel bool) string {
	if viaTunnel {
		return err.Error()
	}
	return err.Error() + " (no internet without the tunnel? Connect the tunnel first, then try again)"
}

func doUpdate(cmd string) int {
	cfg, err := config.Load(config.DefaultPath)
	if err != nil {
		cfg = &config.Config{}
		cfg.Main.UpdateRepo = config.Repo
		cfg.Main.UpdateChannel = "stable"
		cfg.Main.SocksPort = 1080
	}
	var w io.Writer = io.Discard
	if cmd == "install" {
		w = os.Stdout
	}
	cl, tun := updateClient(cfg, w)
	r, err := update.Check(cl, cfg.Main.UpdateRepo, cfg.Main.UpdateChannel, version)
	if err != nil {
		r = &update.Result{Current: version, Error: explainNet(err, tun), Checked: time.Now().Unix()}
	}
	switch cmd {
	case "check":
		update.Save(r)
		b, _ := json.Marshal(r)
		fmt.Println(string(b))
		if r.Error != "" {
			return 1
		}
		return 0
	case "install":
		if r.Error != "" {
			fmt.Println("error:", r.Error)
			return 1
		}
		if !r.Available {
			fmt.Printf("already up to date (v%s)\n", version)
			return 0
		}
		if err := update.Install(cl, r, os.Stdout); err != nil {
			fmt.Println("error:", explainNet(err, tun))
			return 1
		}
		return 0
	}
	usage()
	return 2
}

func scheduleSync() int {
	c, err := config.Load(config.DefaultPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	const tab = "/etc/crontabs/root"
	old, _ := os.ReadFile(tab)
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		if l != "" && !strings.HasSuffix(l, config.CronMark) {
			keep = append(keep, l)
		}
	}
	lines := config.TunnelCron(c, daemon.CtlPath)
	next := strings.Join(append(keep, lines...), "\n")
	if next != "" {
		next += "\n"
	}
	if next != string(old) {
		os.MkdirAll("/etc/crontabs", 0755)
		if err := os.WriteFile(tab, []byte(next), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		exec.Command("/etc/init.d/cron", "enable").Run()
		exec.Command("/etc/init.d/cron", "restart").Run()
	}
	fmt.Printf("ok %d\n", len(lines)/2)
	return 0
}
