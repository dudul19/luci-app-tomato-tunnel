package slowdns

import (
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// MultiPacketConn spreads outgoing queries round-robin over several UDP
// sockets (several source ports, so several flows towards the resolver) and
// merges what comes back. The server tells clients apart by the ClientID in
// the query name, so the source port does not matter to it.
type MultiPacketConn struct {
	conns []net.PacketConn
	next  atomic.Uint32
	in    chan multiPacket
	done  chan struct{}
	once  sync.Once
}

type multiPacket struct {
	b    []byte
	addr net.Addr
	err  error
}

func NewMultiPacketConn(conns []net.PacketConn) *MultiPacketConn {
	m := &MultiPacketConn{conns: conns, in: make(chan multiPacket, 256), done: make(chan struct{})}
	for _, c := range conns {
		go m.read(c)
	}
	return m
}

func (m *MultiPacketConn) read(c net.PacketConn) {
	for {
		buf := make([]byte, 4096)
		n, addr, err := c.ReadFrom(buf)
		select {
		case m.in <- multiPacket{buf[:n], addr, err}:
		case <-m.done:
			return
		}
		if err != nil {
			return
		}
	}
}

func (m *MultiPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case pk := <-m.in:
		if pk.err != nil {
			return 0, nil, pk.err
		}
		return copy(p, pk.b), pk.addr, nil
	case <-m.done:
		return 0, nil, net.ErrClosed
	}
}

func (m *MultiPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	i := m.next.Add(1) % uint32(len(m.conns))
	return m.conns[i].WriteTo(p, addr)
}

func (m *MultiPacketConn) Close() error {
	m.once.Do(func() { close(m.done) })
	var err error
	for _, c := range m.conns {
		if e := c.Close(); e != nil && err == nil {
			err = e
		}
	}
	return err
}

func (m *MultiPacketConn) LocalAddr() net.Addr { return m.conns[0].LocalAddr() }

func (m *MultiPacketConn) SetDeadline(t time.Time) error      { return nil }
func (m *MultiPacketConn) SetReadDeadline(t time.Time) error  { return nil }
func (m *MultiPacketConn) SetWriteDeadline(t time.Time) error { return nil }
