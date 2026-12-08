package daemon

import (
	"bufio"
	"context"
	"net"
	"os"
	"strings"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
)

var (
	routeV4File = "/proc/net/route"
	routeV6File = "/proc/net/ipv6_route"
	wanPoll     = time.Second
	wanMaxWait  = 3 * time.Minute
)

func hasDefaultRoute() bool {
	if f, err := os.Open(routeV4File); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			x := strings.Fields(sc.Text())
			if len(x) >= 8 && x[1] == "00000000" && x[7] == "00000000" && x[0] != TunName {
				f.Close()
				return true
			}
		}
		f.Close()
	}
	if f, err := os.Open(routeV6File); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			x := strings.Fields(sc.Text())
			if len(x) >= 10 && x[1] == "00" && strings.Trim(x[0], "0") == "" && x[9] != "lo" && x[9] != TunName {
				return true
			}
		}
	}
	return false
}

var devHasIP = func(dev string) bool {
	ifc, err := net.InterfaceByName(dev)
	if err != nil || ifc.Flags&net.FlagUp == 0 {
		return false
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
			return true
		}
	}
	return false
}

var wanCheck = hasDefaultRoute

func (d *Daemon) wanReady(p config.Profile) bool {
	if wanCheck() {
		return true
	}
	wan := d.conf().Main.WanIface
	if p.Wan != "" {
		wan = ifaceDev(p.Wan)
	}
	return wan != "" && devHasIP(wan)
}

func (d *Daemon) waitWAN(ctx context.Context, p config.Profile) bool {
	if d.wanReady(p) {
		return true
	}
	d.log.Infof("wan", "Waiting for the internet connection (modem/WAN) before connecting")
	d.set(func(s *Status) { s.State, s.Message = "connecting", "waiting for WAN" })
	t0 := time.Now()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wanPoll):
		}
		if d.wanReady(p) {
			d.log.Infof("wan", "WAN is up after %d s", int(time.Since(t0).Seconds()))
			return true
		}
		if time.Since(t0) >= wanMaxWait {
			d.log.Warnf("wan", "No WAN route after %d s, trying anyway", int(wanMaxWait.Seconds()))
			return true
		}
	}
	return false
}
