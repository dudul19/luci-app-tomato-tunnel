package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/config"
	"github.com/dudul19/tomato-tunnel/internal/daemon"
	"github.com/dudul19/tomato-tunnel/internal/rules"
)

func printJSON(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func rulesCheck(args []string) int {
	if len(args) < 1 {
		printJSON(map[string]string{"error": "no site"})
		return 1
	}
	c, err := config.Load(config.DefaultPath)
	if err != nil {
		printJSON(map[string]string{"error": err.Error()})
		return 1
	}
	in := strings.TrimSpace(strings.ToLower(args[0]))
	in = strings.TrimPrefix(strings.TrimPrefix(in, "https://"), "http://")
	if i := strings.IndexAny(in, "/?#"); i >= 0 {
		in = in[:i]
	}
	port := 443
	var ip netip.Addr
	name := in
	if ap, err := netip.ParseAddrPort(in); err == nil {
		ip, port, name = ap.Addr(), int(ap.Port()), ""
	} else if a, err := netip.ParseAddr(in); err == nil {
		ip, name = a, ""
	} else if h, p, ok := strings.Cut(in, ":"); ok {
		name = h
		fmt.Sscan(p, &port)
	}
	cfg := daemon.RulesConfig(c)
	e := rules.New(cfg)
	out := map[string]any{"site": in, "on": e.On()}
	act, i := e.Match(rules.Query{Name: name, IP: ip, Port: port})
	out["action"], out["rule"], out["index"] = act.String(), e.Label(i), i
	if act == rules.Group {
		out["action"] = e.Target(i)
	}
	out["routing"] = c.Main.Routing
	switch c.Main.Routing {
	case config.RouteDirect:
		out["action"], out["rule"], out["index"] = "Direct", "Direct mode", -1
	case config.RouteGlobal:
		if act != rules.Block {
			out["action"], out["rule"], out["index"] = c.Main.GlobalUse, "Global", -1
		}
	}
	var also []string
	for _, j := range e.Explain(name, ip, port) {
		if j != i {
			also = append(also, e.Label(j)+" · "+e.Rules()[j].String())
		}
	}
	out["also"] = also
	if i >= 0 {
		out["detail"] = e.Rules()[i].String()
	}
	printJSON(out)
	return 0
}

func rulesetTest(args []string) int {
	if len(args) < 1 {
		printJSON(map[string]string{"error": "no link"})
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	var m config.Main
	if c, err := config.Load(config.DefaultPath); err == nil {
		m = c.Main
	}
	b, err := rules.Fetch(ctx, daemon.RulesetClient(m), args[0])
	if err != nil {
		printJSON(map[string]string{"error": err.Error()})
		return 1
	}
	_, st, err := rules.ParseList(b)
	if err != nil {
		printJSON(map[string]any{"error": err.Error(), "stats": st})
		return 1
	}
	printJSON(map[string]any{"ok": true, "stats": st})
	return 0
}

func rulesetUpdate(args []string) int {
	c, err := config.Load(config.DefaultPath)
	if err != nil {
		printJSON(map[string]string{"error": err.Error()})
		return 1
	}
	res := map[string]any{}
	bad := 0
	for _, s := range c.Main.RuleSets {
		if len(args) > 0 && args[0] != "all" && args[0] != s.ID {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		m, err := rules.Update(ctx, daemon.RulesetClient(c.Main), daemon.RulesDir, s.ID, s.URL)
		cancel()
		if err != nil {
			bad++
		}
		res[s.ID] = m
	}
	printJSON(res)
	if bad > 0 {
		return 1
	}
	return 0
}

func rulesetPrune() int {
	c, err := config.Load(config.DefaultPath)
	if err != nil {
		return 1
	}
	keep := map[string]bool{}
	for _, s := range c.Main.RuleSets {
		keep[s.ID] = true
	}
	ents, _ := os.ReadDir(daemon.RulesDir)
	for _, e := range ents {
		id := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".list"), ".json")
		if !keep[id] {
			rules.Remove(daemon.RulesDir, id)
		}
	}
	fmt.Println("ok")
	return 0
}

func rulesState() int {
	c, err := config.Load(config.DefaultPath)
	sets := map[string]rules.Meta{}
	if err == nil {
		for _, s := range c.Main.RuleSets {
			sets[s.ID] = rules.ReadMeta(daemon.RulesDir, s.ID)
		}
	}
	printJSON(map[string]any{"on": false, "sets": sets, "groups_now": groupsNow()})
	return 0
}

func groupsNow() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(daemon.GroupsNowFile); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func groupSet(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: group-set <group> <member>")
		return 1
	}
	c, err := config.Load(config.DefaultPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	g, ok := c.Group(args[0])
	if !ok {
		fmt.Fprintln(os.Stderr, "group not found")
		return 1
	}
	found := false
	for _, m := range g.Members {
		found = found || m == args[1]
	}
	if !found {
		fmt.Fprintln(os.Stderr, "not a member of this group")
		return 1
	}
	if err := daemon.SaveGroupNow(g.Name, args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("ok")
	return 0
}
