package xnative

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

type UDP struct {
	c      *Client
	onPkt  func(src *net.UDPAddr, data []byte)
	mu     sync.Mutex
	sess   map[string]*udpSess
	closed bool
}

type udpSess struct {
	conn net.Conn
	wmu  sync.Mutex
	last time.Time
}

func (c *Client) UDP(onPacket func(src *net.UDPAddr, data []byte)) *UDP {
	u := &UDP{c: c, onPkt: onPacket, sess: map[string]*udpSess{}}
	go u.reap()
	return u
}

func (u *UDP) reap() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		u.mu.Lock()
		if u.closed {
			u.mu.Unlock()
			return
		}
		for k, s := range u.sess {
			if time.Since(s.last) > 3*time.Minute {
				s.conn.Close()
				delete(u.sess, k)
			}
		}
		u.mu.Unlock()
	}
}

func (u *UDP) key(dst *net.UDPAddr) string {
	if u.c.cfg.Proto == "trojan" {
		return "*"
	}
	return dst.String()
}

func (u *UDP) session(dst *net.UDPAddr) (*udpSess, error) {
	k := u.key(dst)
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return nil, net.ErrClosed
	}
	if s := u.sess[k]; s != nil {
		s.last = time.Now()
		u.mu.Unlock()
		return s, nil
	}
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a := Addr{dst.IP.String(), dst.Port}
	conn, err := u.c.open(ctx, 2, a)
	if err != nil {
		return nil, err
	}
	s := &udpSess{conn: conn, last: time.Now()}
	u.mu.Lock()
	if o := u.sess[k]; o != nil || u.closed {
		u.mu.Unlock()
		conn.Close()
		if o == nil {
			return nil, net.ErrClosed
		}
		return o, nil
	}
	u.sess[k] = s
	u.mu.Unlock()
	go u.readLoop(k, s, dst)
	return s, nil
}

func (u *UDP) drop(k string, s *udpSess) {
	u.mu.Lock()
	if u.sess[k] == s {
		delete(u.sess, k)
	}
	u.mu.Unlock()
	s.conn.Close()
}

func (u *UDP) readLoop(k string, s *udpSess, dst *net.UDPAddr) {
	defer u.drop(k, s)
	switch u.c.cfg.Proto {
	case "vmess":
		v := s.conn.(*vmessConn)
		for {
			p, err := v.readPacket()
			if err != nil {
				return
			}
			s.last = time.Now()
			u.onPkt(dst, p)
		}
	case "trojan":
		r := s.conn
		for {
			src, p, err := readTrojanUDP(r)
			if err != nil {
				return
			}
			s.last = time.Now()
			u.onPkt(src, p)
		}
	default:
		var lb [2]byte
		for {
			if _, err := io.ReadFull(s.conn, lb[:]); err != nil {
				return
			}
			p := make([]byte, binary.BigEndian.Uint16(lb[:]))
			if _, err := io.ReadFull(s.conn, p); err != nil {
				return
			}
			s.last = time.Now()
			u.onPkt(dst, p)
		}
	}
}

func readTrojanUDP(r io.Reader) (*net.UDPAddr, []byte, error) {
	var t [1]byte
	if _, err := io.ReadFull(r, t[:]); err != nil {
		return nil, nil, err
	}
	var host string
	var ip net.IP
	switch t[0] {
	case 1:
		ip = make(net.IP, 4)
		if _, err := io.ReadFull(r, ip); err != nil {
			return nil, nil, err
		}
	case 4:
		ip = make(net.IP, 16)
		if _, err := io.ReadFull(r, ip); err != nil {
			return nil, nil, err
		}
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return nil, nil, err
		}
		h := make([]byte, l[0])
		if _, err := io.ReadFull(r, h); err != nil {
			return nil, nil, err
		}
		host = string(h)
	default:
		return nil, nil, errors.New("Trojan: bad UDP packet")
	}
	var hd [6]byte
	if _, err := io.ReadFull(r, hd[:]); err != nil {
		return nil, nil, err
	}
	port := int(binary.BigEndian.Uint16(hd[:2]))
	n := int(binary.BigEndian.Uint16(hd[2:4]))
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return nil, nil, err
	}
	if ip == nil {
		if a, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port))); err == nil {
			return a, p, nil
		}
		return &net.UDPAddr{Port: port}, p, nil
	}
	return &net.UDPAddr{IP: ip, Port: port}, p, nil
}

func (u *UDP) Send(dst *net.UDPAddr, data []byte) error {
	if len(data) > 65000 {
		return errors.New("packet too big")
	}
	s, err := u.session(dst)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.last = time.Now()
	var b []byte
	switch u.c.cfg.Proto {
	case "vmess":
		_, err = s.conn.Write(data)
		return err
	case "trojan":
		b = Addr{dst.IP.String(), dst.Port}.socks(nil)
		b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
		b = append(b, '\r', '\n')
	default:
		b = binary.BigEndian.AppendUint16(nil, uint16(len(data)))
	}
	b = append(b, data...)
	_, err = s.conn.Write(b)
	return err
}

func (u *UDP) Close() {
	u.mu.Lock()
	u.closed = true
	ss := u.sess
	u.sess = map[string]*udpSess{}
	u.mu.Unlock()
	for _, s := range ss {
		s.conn.Close()
	}
}
