package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasDefaultRoute(t *testing.T) {
	dir := t.TempDir()
	v4, v6 := filepath.Join(dir, "route"), filepath.Join(dir, "ipv6_route")
	oldV4, oldV6 := routeV4File, routeV6File
	routeV4File, routeV6File = v4, v6
	defer func() { routeV4File, routeV6File = oldV4, oldV6 }()

	head := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	os.WriteFile(v4, []byte(head+"br-lan\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"), 0600)
	os.WriteFile(v6, []byte(""), 0600)
	if hasDefaultRoute() {
		t.Fatal("LAN route only: want no default route")
	}
	os.WriteFile(v4, []byte(head+"usb0\t00000000\t012AA8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"), 0600)
	if !hasDefaultRoute() {
		t.Fatal("default via usb0 not found")
	}
	os.WriteFile(v4, []byte(head+"tt0\t00000000\t00000000\t0001\t0\t0\t0\t00000000\t0\t0\t0\n"), 0600)
	if hasDefaultRoute() {
		t.Fatal("tunnel default route must not count as WAN")
	}
	os.WriteFile(v6, []byte("00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003     wan6\n"), 0600)
	if !hasDefaultRoute() {
		t.Fatal("IPv6 default route not found")
	}
}
