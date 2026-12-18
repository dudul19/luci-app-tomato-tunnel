package xnative

import (
	"encoding/binary"
	"errors"
	"net"
	"strconv"
)

type Addr struct {
	Host string
	Port int
}

func ParseAddr(a string) (Addr, error) {
	h, p, err := net.SplitHostPort(a)
	if err != nil {
		return Addr{}, err
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 0 || n > 65535 {
		return Addr{}, errors.New("bad port")
	}
	if len(h) > 255 {
		return Addr{}, errors.New("host too long")
	}
	return Addr{h, n}, nil
}

func (a Addr) String() string { return net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) }

func (a Addr) put(b []byte, v4, dom, v6 byte) []byte {
	ip := net.ParseIP(a.Host)
	switch {
	case ip == nil:
		b = append(b, dom, byte(len(a.Host)))
		b = append(b, a.Host...)
	case ip.To4() != nil:
		b = append(b, v4)
		b = append(b, ip.To4()...)
	default:
		b = append(b, v6)
		b = append(b, ip.To16()...)
	}
	return b
}

func (a Addr) vless(b []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(a.Port))
	return a.put(b, 1, 2, 3)
}

func (a Addr) socks(b []byte) []byte {
	b = a.put(b, 1, 3, 4)
	return binary.BigEndian.AppendUint16(b, uint16(a.Port))
}
