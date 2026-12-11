package rules

import (
	"sort"
	"strconv"
	"strings"
)

const XrayMaxEntries = 30000

func outTag(a Action) string {
	switch a {
	case Direct:
		return "direct"
	case Block:
		return "block"
	}
	return "proxy"
}

func (l *List) xrayDomains() []string {
	var out []string
	for d := range l.full {
		out = append(out, "full:"+d)
	}
	for d := range l.suffix {
		out = append(out, "domain:"+d)
	}
	out = append(out, l.kw...)
	sort.Strings(out)
	return out
}

func (l *List) xrayPorts() string {
	var out []string
	for _, p := range l.ports {
		if p.lo == p.hi {
			out = append(out, strconv.Itoa(int(p.lo)))
		} else {
			out = append(out, strconv.Itoa(int(p.lo))+"-"+strconv.Itoa(int(p.hi)))
		}
	}
	return strings.Join(out, ",")
}

func (e *Engine) XrayRules(skipGeoDirect bool) ([]any, []string) {
	if !e.On() {
		return nil, nil
	}
	var out []any
	var notes []string
	budget := XrayMaxEntries
	add := func(tag string, key string, vals []string) {
		if len(vals) == 0 {
			return
		}
		out = append(out, map[string]any{"type": "field", key: vals, "outboundTag": tag})
	}
	for i, r := range e.rules {
		tag := outTag(r.Action)
		switch r.Type {
		case TDomain:
			add(tag, "domain", []string{"full:" + r.Value})
		case TSuffix:
			add(tag, "domain", []string{"domain:" + r.Value})
		case TKeyword:
			add(tag, "domain", []string{r.Value})
		case TCIDR, TCIDR6:
			add(tag, "ip", []string{r.Value})
		case TPort:
			p := r.Value
			out = append(out, map[string]any{"type": "field", "port": p, "outboundTag": tag})
		case TGeoIP:
			if skipGeoDirect && r.Action == Direct {
				continue
			}
			add(tag, "ip", r.list.Prefixes())
		case TSet:
			if r.list == nil {
				continue
			}
			n := r.list.Size()
			if n > budget {
				if r.Action != Block {
					notes = append(notes, e.Label(i)+" is too big for Xray, skipped there")
				}
				continue
			}
			budget -= n
			add(tag, "domain", r.list.xrayDomains())
			add(tag, "ip", r.list.Prefixes())
			if ps := r.list.xrayPorts(); ps != "" {
				out = append(out, map[string]any{"type": "field", "port": ps, "outboundTag": tag})
			}
		}
	}
	if e.def != Tunnel {
		out = append(out, map[string]any{"type": "field", "network": "tcp,udp", "outboundTag": outTag(e.def)})
	}
	return out, notes
}

func (e *Engine) GeoDirect() bool {
	if e == nil {
		return false
	}
	for _, r := range e.rules {
		if r.Type == TGeoIP && r.Action == Direct {
			return true
		}
	}
	return false
}
