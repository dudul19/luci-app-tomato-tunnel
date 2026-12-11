package proxy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/logx"
	"github.com/dudul19/tomato-tunnel/internal/netx"
	"golang.org/x/net/dns/dnsmessage"
)

type DNS struct {
	Addr   string
	Server string
	Up     Upstream
	Log    *logx.Logger

	OnAnswer func(name string, ips []net.IP, ttl uint32)
	Block    func(name, mac string) bool
	pc       net.PacketConn
	ln       net.Listener

	mu    sync.Mutex
	slots [dnsConns]*dnsConn
	turn  int
}

const dnsConns = 2

type dnsConn struct {
	c       net.Conn
	wmu     sync.Mutex
	mu      sync.Mutex
	pending map[uint16]dnsWait
	next    uint16
	dead    bool
	misses  int
}

type dnsWait struct {
	id uint16
	ch chan []byte
}

var errDNSConn = errors.New("dns connection closed")

func (d *DNS) Start() error {
	pc, err := net.ListenPacket("udp", d.Addr)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", d.Addr)
	if err != nil {
		pc.Close()
		return err
	}
	d.pc, d.ln = pc, ln
	go func() {
		buf := make([]byte, 4096)
		sem := make(chan struct{}, 256)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := append([]byte{}, buf[:n]...)
			select {
			case sem <- struct{}{}:
			default:
				// Too many queries in flight: drop this one, the client
				// retries. Keeps a query flood from piling up goroutines.
				continue
			}
			go func() {
				defer func() { <-sem }()
				if ans := d.ask(q); ans != nil {
					pc.WriteTo(ans, from)
				}
			}()
		}
	}()
	go netx.Serve(ln, d.serveTCP)
	return nil
}

func (d *DNS) serveTCP(c net.Conn) {
	defer c.Close()
	for {
		c.SetDeadline(time.Now().Add(30 * time.Second))
		h := make([]byte, 2)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(h))
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		ans := d.ask(q)
		if ans == nil {
			return
		}
		c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(ans))), ans...))
	}
}

func (d *DNS) ask(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	q, mac := takeMAC(q)
	if d.Block != nil {
		if r := d.blocked(q, mac); r != nil {
			return r
		}
	}
	ans, err := d.askKept(q)
	if errors.Is(err, errDNSConn) {
		ans, err = d.askKept(q)
	}
	if err != nil {
		d.Log.Debugf("dns", "%v", err)
		return servfail(q)
	}
	if d.OnAnswer != nil {
		d.report(ans)
	}
	return ans
}

func (d *DNS) conn() (*dnsConn, error) {
	d.mu.Lock()
	d.turn++
	i := d.turn % dnsConns
	dc := d.slots[i]
	if dc != nil {
		dc.mu.Lock()
		dead := dc.dead
		dc.mu.Unlock()
		if !dead {
			d.mu.Unlock()
			return dc, nil
		}
	}
	d.mu.Unlock()
	c, err := d.Up.Dial(d.Server)
	if err != nil {
		return nil, err
	}
	nc := &dnsConn{c: c, pending: map[uint16]dnsWait{}, next: uint16(time.Now().UnixNano())}
	go nc.read()
	d.mu.Lock()
	if old := d.slots[i]; old != nil && old != dc {

		old.mu.Lock()
		dead := old.dead
		old.mu.Unlock()
		if !dead {
			d.mu.Unlock()
			nc.close()
			return old, nil
		}
	}
	d.slots[i] = nc
	d.mu.Unlock()
	return nc, nil
}

func (d *DNS) askKept(q []byte) ([]byte, error) {
	dc, err := d.conn()
	if err != nil {
		return nil, err
	}
	ch := make(chan []byte, 1)
	dc.mu.Lock()
	if dc.dead {
		dc.mu.Unlock()
		return nil, errDNSConn
	}
	dc.next++
	for _, busy := dc.pending[dc.next]; busy; _, busy = dc.pending[dc.next] {
		dc.next++
	}
	id := dc.next
	dc.pending[id] = dnsWait{id: binary.BigEndian.Uint16(q), ch: ch}
	dc.mu.Unlock()
	m := make([]byte, 2+len(q))
	binary.BigEndian.PutUint16(m, uint16(len(q)))
	copy(m[2:], q)
	binary.BigEndian.PutUint16(m[2:], id)
	dc.wmu.Lock()
	dc.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = dc.c.Write(m)
	dc.wmu.Unlock()
	if err != nil {
		dc.close()
		return nil, errDNSConn
	}
	select {
	case ans, ok := <-ch:
		if !ok {
			return nil, errDNSConn
		}
		return ans, nil
	case <-time.After(5 * time.Second):
		// One lost answer (common on slow links such as SlowDNS) no longer
		// tears down the connection and every query waiting on it; only a
		// run of misses means the connection itself is stuck.
		dc.mu.Lock()
		delete(dc.pending, id)
		dc.misses++
		stuck := dc.misses >= 3
		dc.mu.Unlock()
		if stuck {
			dc.close()
		}
		return nil, errors.New("dns: no answer in 5 s")
	}
}

func (dc *dnsConn) read() {
	defer dc.close()
	h := make([]byte, 2)
	for {
		if _, err := io.ReadFull(dc.c, h); err != nil {
			return
		}
		ans := make([]byte, binary.BigEndian.Uint16(h))
		if _, err := io.ReadFull(dc.c, ans); err != nil || len(ans) < 12 {
			return
		}
		id := binary.BigEndian.Uint16(ans)
		dc.mu.Lock()
		w, ok := dc.pending[id]
		delete(dc.pending, id)
		dc.misses = 0
		dc.mu.Unlock()
		if ok {
			binary.BigEndian.PutUint16(ans, w.id)
			w.ch <- ans
		}
	}
}

func (dc *dnsConn) close() {
	dc.mu.Lock()
	if dc.dead {
		dc.mu.Unlock()
		return
	}
	dc.dead = true
	p := dc.pending
	dc.pending = map[uint16]dnsWait{}
	dc.mu.Unlock()
	dc.c.Close()
	for _, w := range p {
		close(w.ch)
	}
}

func (d *DNS) report(ans []byte) {
	var p dnsmessage.Parser
	if _, err := p.Start(ans); err != nil {
		return
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) == 0 {
		return
	}
	rs, err := p.AllAnswers()
	if err != nil {
		return
	}
	var ips []net.IP
	ttl := uint32(0)
	for _, r := range rs {
		switch b := r.Body.(type) {
		case *dnsmessage.AResource:
			ips = append(ips, net.IP(b.A[:]))
		case *dnsmessage.AAAAResource:
			ips = append(ips, net.IP(b.AAAA[:]))
		default:
			continue
		}
		if ttl == 0 || r.Header.TTL < ttl {
			ttl = r.Header.TTL
		}
	}
	if len(ips) > 0 {
		d.OnAnswer(qs[0].Name.String(), ips, ttl)
	}
}

const ednsMAC = 65001

func takeMAC(q []byte) ([]byte, string) {
	if !bytes.Contains(q, []byte{0xfd, 0xe9}) {
		return q, ""
	}
	var m dnsmessage.Message
	if m.Unpack(q) != nil {
		return q, ""
	}
	mac, found := "", false
	for i := range m.Additionals {
		o, ok := m.Additionals[i].Body.(*dnsmessage.OPTResource)
		if !ok {
			continue
		}
		keep := o.Options[:0]
		for _, op := range o.Options {
			if op.Code == ednsMAC {
				found = true
				if len(op.Data) == 6 {
					mac = net.HardwareAddr(op.Data).String()
				}
				continue
			}
			keep = append(keep, op)
		}
		o.Options = keep
	}
	if !found {
		return q, ""
	}
	out, err := m.Pack()
	if err != nil {
		return q, mac
	}
	return out, mac
}

func (d *DNS) blocked(q []byte, mac string) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(q)
	if err != nil {
		return nil
	}
	qs, err := p.AllQuestions()
	if err != nil || len(qs) != 1 {
		return nil
	}
	name := qs[0].Name.String()
	if !d.Block(name, mac) {
		return nil
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true})
	b.EnableCompression()
	if b.StartQuestions() != nil || b.Question(qs[0]) != nil || b.StartAnswers() != nil {
		return nil
	}
	rh := dnsmessage.ResourceHeader{Name: qs[0].Name, Class: dnsmessage.ClassINET, TTL: 60}
	switch qs[0].Type {
	case dnsmessage.TypeA:
		b.AResource(rh, dnsmessage.AResource{})
	case dnsmessage.TypeAAAA:
		b.AAAAResource(rh, dnsmessage.AAAAResource{})
	}
	out, err := b.Finish()
	if err != nil {
		return nil
	}
	return out
}

func servfail(q []byte) []byte {
	r := append([]byte{}, q...)
	r[2] |= 0x80
	r[3] = (r[3] & 0xF0) | 0x2
	r[3] |= 0x80

	for i := 6; i < 12; i++ {
		r[i] = 0
	}
	return r
}

func (d *DNS) Close() {
	d.mu.Lock()
	for _, dc := range d.slots {
		if dc != nil {
			go dc.close()
		}
	}
	d.mu.Unlock()
	if d.pc != nil {
		d.pc.Close()
	}
	if d.ln != nil {
		d.ln.Close()
	}
}

func BlockedAnswer(d *DNS, q []byte) []byte { q, mac := takeMAC(q); return d.blocked(q, mac) }

func TakeMAC(q []byte) ([]byte, string) { return takeMAC(q) }
