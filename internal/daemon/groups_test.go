package daemon

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/logx"
)

func groupDaemon(t *testing.T) *Daemon {
	GroupsNowFile = filepath.Join(t.TempDir(), "groups-now")
	d := &Daemon{log: logx.New(t.TempDir()+"/log", 100, false), bal: newBalancer(), grp: newGroupMgr()}
	c := &config.Config{
		Main:     config.Main{RulesOn: true, RulesDefault: "tunnel"},
		Profiles: []config.Profile{{ID: "p1", Name: "Ten SSH", Type: "ssh", Host: "ssh.test", Port: 443}, {ID: "p2", Name: "Atha", Type: "xray", Host: "x.test", Port: 443}},
		Groups: []config.Group{
			{Name: "Bank", Type: "select", Members: []string{config.MemberTunnel, "p1", config.MemberDirect}, Fail: "tunnel"},
			{Name: "Streaming", Type: "fallback", Members: []string{"g:Loop", "p2", config.MemberTunnel}, Fail: "tunnel"},
			{Name: "Loop", Type: "fallback", Members: []string{"g:Streaming", config.MemberDirect}, Fail: "tunnel"},
			{Name: "Mati", Type: "fallback", Members: []string{"gone"}, Fail: "block"},
		},
	}
	d.cfgp.Store(c)
	return d
}

func kinds(hs []hop) []hopKind {
	var out []hopKind
	for _, h := range hs {
		out = append(out, h.kind)
	}
	return out
}

func TestGroupHops(t *testing.T) {
	d := groupDaemon(t)
	bank, _ := d.conf().Group("Bank")
	if k := kinds(d.groupHops(bank, 0, map[string]bool{})); len(k) != 1 || k[0] != hopTunnel {
		t.Fatalf("select default: %v", k)
	}
	if err := d.GroupSet("Bank", config.MemberDirect); err != nil {
		t.Fatal(err)
	}
	if k := kinds(d.groupHops(bank, 0, map[string]bool{})); len(k) != 1 || k[0] != hopDirect {
		t.Fatalf("select direct: %v", k)
	}
	if d.GroupSet("Bank", "p9") == nil || d.GroupSet("Streaming", "p2") == nil {
		t.Fatal("bad member or non-select group accepted")
	}
	d2 := &Daemon{grp: newGroupMgr()}
	if d2.grp.now["Bank"] != config.MemberDirect {
		t.Fatalf("choice not saved: %v", d2.grp.now)
	}
	st, _ := d.conf().Group("Streaming")
	hs := d.groupHops(st, 0, map[string]bool{})
	if k := kinds(hs); len(k) != 3 || k[0] != hopDirect || k[1] != hopProfile || k[2] != hopTunnel || hs[1].p.ID != "p2" {
		t.Fatalf("nested with loop: %v", k)
	}
}

func TestGroupDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	d := groupDaemon(t)
	if err := d.GroupSet("Bank", config.MemberDirect); err != nil {
		t.Fatal(err)
	}
	c, err := d.groupDial("Bank", ln.Addr().String(), "#1 test")
	if err != nil {
		t.Fatalf("direct member: %v", err)
	}
	if n := d.grp.conns["Bank"]; n != 1 {
		t.Fatalf("conns %d", n)
	}
	c.Close()
	c.Close()
	if n := d.grp.conns["Bank"]; n != 0 {
		t.Fatalf("conns after close %d", n)
	}
	if _, err := d.groupDial("Mati", ln.Addr().String(), ""); !errors.Is(err, errBlocked) {
		t.Fatalf("fail=block: %v", err)
	}
	st := d.groupStates()
	if len(st) != 4 || st[0].Now != "Direct" || st[0].State != "idle" {
		t.Fatalf("states %+v", st)
	}
}

func TestNestedGroupMarkedUsed(t *testing.T) {
	d := groupDaemon(t)
	s, _ := d.conf().Group("Streaming")
	d.groupHops(s, 0, map[string]bool{})
	d.grp.mu.Lock()
	_, ok := d.grp.used["Loop"]
	d.grp.mu.Unlock()
	if !ok {
		t.Fatal("nested group Loop not marked as used, its ping test would never run")
	}
}

func TestReservedGroupNames(t *testing.T) {
	for _, n := range []string{"Tomato", "mode", "GLOBAL", "Direct"} {
		if config.GroupNameOK(n) {
			t.Errorf("%q should be reserved", n)
		}
	}
	if !config.GroupNameOK("Best Ping") {
		t.Error("Best Ping should be allowed")
	}
}

func TestLocalNetErr(t *testing.T) {
	for _, c := range []struct {
		e  error
		ok bool
	}{
		{fmt.Errorf("x: %w", syscall.ENODEV), true},
		{errors.New(`Xray: no answer (Get "http://x": dial tcp 1.2.3.4:443: no such device)`), true},
		{errors.New("dial tcp: connect: network is unreachable"), true},
		{errors.New("Xray: no answer through the server"), false},
	} {
		if localNetErr(c.e) != c.ok {
			t.Errorf("%v: want %v", c.e, c.ok)
		}
	}
}
