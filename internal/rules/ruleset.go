package rules

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"time"
)

const (
	MaxEntries  = 500000
	MaxDownload = 32 << 20
)

type Stats struct {
	Full     int    `json:"full"`
	Suffix   int    `json:"suffix"`
	Keyword  int    `json:"keyword"`
	IPs      int    `json:"ips"`
	Ports    int    `json:"ports"`
	Skipped  int    `json:"skipped"`
	Format   string `json:"format"`
	Bytes    int    `json:"bytes"`
	Total    int    `json:"total"`
	MemoryKB int    `json:"memory_kb"`
}

type Meta struct {
	URL     string `json:"url"`
	Updated int64  `json:"updated"`
	Tried   int64  `json:"tried"`
	Error   string `json:"error,omitempty"`
	Stats
}

func ListPath(dir, id string) string { return filepath.Join(dir, id+".list") }

func MetaPath(dir, id string) string { return filepath.Join(dir, id+".json") }

func ReadMeta(dir, id string) Meta {
	var m Meta
	if b, err := os.ReadFile(MetaPath(dir, id)); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func writeMeta(dir, id string, m Meta) {
	b, _ := json.Marshal(m)
	writeAtomic(MetaPath(dir, id), b)
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func memoryKB(s Stats) int {
	return (s.Full+s.Suffix)*24/1024 + s.Keyword/10 + s.IPs*24/1024
}

type entry struct {
	kind byte
	val  string
}

func ParseList(data []byte) ([]entry, Stats, error) {
	var out []entry
	var st Stats
	seen := map[string]struct{}{}
	add := func(kind byte, v string) error {
		k := string(kind) + v
		if _, dup := seen[k]; dup {
			return nil
		}
		if len(out) >= MaxEntries {
			return fmt.Errorf("more than %d entries", MaxEntries)
		}
		seen[k] = struct{}{}
		out = append(out, entry{kind, v})
		switch kind {
		case 'F':
			st.Full++
		case 'S':
			st.Suffix++
		case 'K':
			st.Keyword++
		case 'N':
			st.IPs++
		case 'P':
			st.Ports++
		}
		return nil
	}
	formats := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		kind, v, f := parseLine(sc.Text())
		if f != "" {
			formats[f]++
		}
		if kind == 0 {
			if v != "" {
				st.Skipped++
			}
			continue
		}
		if err := add(kind, v); err != nil {
			return nil, st, err
		}
	}
	best := 0
	for f, n := range formats {
		if n > best {
			best, st.Format = n, f
		}
	}
	st.Bytes = len(data)
	st.Total = st.Full + st.Suffix + st.Keyword + st.IPs + st.Ports
	st.MemoryKB = memoryKB(st)
	if st.Total == 0 {
		return nil, st, errors.New("no sites or IPs found in this file")
	}
	return out, st, nil
}

var hostsLead = []string{"0.0.0.0", "127.0.0.1", "::", "::1", "::0"}

func parseLine(raw string) (byte, string, string) {
	s := strings.TrimSpace(raw)
	if s == "" || s[0] == '#' || s[0] == '!' || strings.HasPrefix(s, "//") || s == "payload:" || s[0] == '[' {
		return 0, "", ""
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	yaml := false
	if strings.HasPrefix(s, "- ") || s == "-" {
		s, yaml = strings.TrimSpace(s[1:]), true
	}
	s = strings.Trim(s, "'\"")
	if s == "" {
		return 0, "", ""
	}
	f := strings.Fields(s)
	if len(f) >= 2 {
		for _, h := range hostsLead {
			if f[0] == h {
				d := cleanDomain(f[1])
				if d == "" || d == "localhost" || d == "localhost.localdomain" || d == "broadcasthost" || d == "local" || d == "0.0.0.0" {
					return 0, "x", "hosts"
				}
				return 'S', d, "hosts"
			}
		}
		return 0, "x", ""
	}
	format := "domain list"
	if yaml {
		format = "Clash YAML"
	}
	if strings.Contains(s, ",") {
		p := strings.Split(s, ",")
		t, v := strings.ToUpper(strings.TrimSpace(p[0])), strings.TrimSpace(p[1])
		if !yaml {
			format = "Clash list"
		}
		switch t {
		case TDomain:
			if d := cleanLabel(v); d != "" {
				return 'F', d, format
			}
		case TSuffix:
			if d := cleanLabel(v); d != "" {
				return 'S', d, format
			}
		case TPort:
			if lo, hi, err := parsePorts(v); err == nil {
				return 'P', strconv.Itoa(lo) + "-" + strconv.Itoa(hi), format
			}
		case TKeyword:
			if v = strings.ToLower(v); v != "" {
				return 'K', v, format
			}
		case TCIDR, TCIDR6:
			if p, err := parsePrefix(v); err == nil {
				return 'N', p.String(), format
			}
		}
		return 0, "x", format
	}
	if strings.HasPrefix(s, "||") {
		d := strings.TrimSuffix(strings.TrimPrefix(s, "||"), "^")
		if d = cleanDomain(d); d != "" {
			return 'S', d, "adblock"
		}
		return 0, "x", "adblock"
	}
	if p, err := parsePrefix(s); err == nil && strings.ContainsAny(s, ":/") || err == nil && isIP(s) {
		return 'N', p.String(), "IP list"
	}
	if strings.HasPrefix(s, "+.") || strings.HasPrefix(s, "*.") || strings.HasPrefix(s, ".") {
		if d := cleanDomain(strings.TrimLeft(s, "+*.")); d != "" {
			return 'S', d, format
		}
		return 0, "x", format
	}
	if d := cleanDomain(s); d != "" {
		return 'S', d, format
	}
	return 0, "x", ""
}

func isIP(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '.') {
			return false
		}
	}
	return strings.Count(s, ".") == 3
}

func cleanLabel(s string) string {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "+."), "*.")
	if !strings.Contains(s, ".") {
		s = strings.ToLower(s)
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
		return s
	}
	return cleanDomain(s)
}

func cleanDomain(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	for _, c := range s {
		if c > 127 {
			if a, err := idna.Lookup.ToASCII(s); err == nil {
				s = a
			}
			break
		}
	}
	if s == "" || len(s) > 253 || !strings.Contains(s, ".") && s != "localhost" {
		return ""
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return ""
		}
	}
	return s
}

func saveList(path string, es []entry) error {
	var b bytes.Buffer
	for _, e := range es {
		b.WriteByte(e.kind)
		b.WriteByte(' ')
		b.WriteString(e.val)
		b.WriteByte('\n')
	}
	return writeAtomic(path, b.Bytes())
}

func LoadList(path string) (*List, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := &List{}
	var full, suffix []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		t := sc.Text()
		if len(t) < 3 || t[1] != ' ' {
			continue
		}
		v := t[2:]
		switch t[0] {
		case 'F':
			full = append(full, v)
		case 'S':
			suffix = append(suffix, v)
		case 'K':
			l.kw = append(l.kw, v)
		case 'N':
			if p, err := parsePrefix(v); err == nil {
				l.addPrefix(p)
			}
		case 'P':
			if lo, hi, err := parsePorts(v); err == nil {
				l.ports = append(l.ports, v4range{uint32(lo), uint32(hi)})
			}
		}
	}
	l.full, l.suffix = newNameSet(full), newNameSet(suffix)
	l.finish()
	return l, sc.Err()
}

func IsLocal(url string) bool {
	return strings.HasPrefix(url, "/") || strings.HasPrefix(url, "file://")
}

func LocalPath(url string) string { return strings.TrimPrefix(url, "file://") }

func readLocal(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxDownload {
		return nil, fmt.Errorf("file is larger than %d MB", MaxDownload>>20)
	}
	return b, nil
}

func Fetch(ctx context.Context, cl *http.Client, url string) ([]byte, error) {
	if IsLocal(url) {
		return readLocal(LocalPath(url))
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, errors.New("use a link (http:// or https://) or a file path on the router")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tomato-tunnel")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxDownload {
		return nil, fmt.Errorf("file is larger than %d MB", MaxDownload>>20)
	}
	return b, nil
}

func Update(ctx context.Context, cl *http.Client, dir, id, url string) (Meta, error) {
	m := ReadMeta(dir, id)
	m.URL, m.Tried = url, time.Now().Unix()
	fail := func(err error) (Meta, error) {
		m.Error = err.Error()
		os.MkdirAll(dir, 0755)
		writeMeta(dir, id, m)
		return m, err
	}
	b, err := Fetch(ctx, cl, url)
	if err != nil {
		return fail(err)
	}
	es, st, err := ParseList(b)
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fail(err)
	}
	if err := saveList(ListPath(dir, id), es); err != nil {
		return fail(err)
	}
	m.Stats, m.Updated, m.Error = st, time.Now().Unix(), ""
	writeMeta(dir, id, m)
	return m, nil
}

func Remove(dir, id string) {
	os.Remove(ListPath(dir, id))
	os.Remove(MetaPath(dir, id))
}
