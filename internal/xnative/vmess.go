package xnative

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"hash/crc32"
	"hash/fnv"
	"io"
	"net"
	"sync"
	"time"
)

func vmessKDF(key []byte, path ...[]byte) []byte {
	mk := func(k []byte, inner func() hash.Hash) func() hash.Hash {
		return func() hash.Hash { return hmac.New(inner, k) }
	}
	h := mk([]byte("VMess AEAD KDF"), sha256.New)
	for _, p := range path {
		h = mk(p, h)
	}
	m := h()
	m.Write(key)
	return m.Sum(nil)
}

func gcm(key []byte) cipher.AEAD {
	b, _ := aes.NewCipher(key)
	a, _ := cipher.NewGCM(b)
	return a
}

type vmessSess struct {
	cmdKey  [16]byte
	reqKey  [16]byte
	reqIV   [16]byte
	respKey []byte
	respIV  []byte
	respV   byte
}

func newVmess(id [16]byte) *vmessSess {
	s := &vmessSess{}
	s.cmdKey = md5.Sum(append(id[:], []byte("c48619fe-8f02-49e0-b9e9-edf763e17e21")...))
	rand.Read(s.reqKey[:])
	rand.Read(s.reqIV[:])
	var v [1]byte
	rand.Read(v[:])
	s.respV = v[0]
	k := sha256.Sum256(s.reqKey[:])
	iv := sha256.Sum256(s.reqIV[:])
	s.respKey, s.respIV = k[:16], iv[:16]
	return s
}

func (s *vmessSess) header(cmd byte, a Addr) []byte {
	b := make([]byte, 0, 96)
	b = append(b, 1)
	b = append(b, s.reqIV[:]...)
	b = append(b, s.reqKey[:]...)
	b = append(b, s.respV, 0x01, 0x03, 0, cmd)
	b = a.vless(b)
	f := fnv.New32a()
	f.Write(b)
	b = f.Sum(b)

	var aid [16]byte
	binary.BigEndian.PutUint64(aid[:8], uint64(time.Now().Unix()))
	rand.Read(aid[8:12])
	binary.BigEndian.PutUint32(aid[12:], crc32.ChecksumIEEE(aid[:12]))
	blk, _ := aes.NewCipher(vmessKDF(s.cmdKey[:], []byte("AES Auth ID Encryption"))[:16])
	blk.Encrypt(aid[:], aid[:])

	var nonce [8]byte
	rand.Read(nonce[:])
	lk := vmessKDF(s.cmdKey[:], []byte("VMess Header AEAD Key_Length"), aid[:], nonce[:])[:16]
	li := vmessKDF(s.cmdKey[:], []byte("VMess Header AEAD Nonce_Length"), aid[:], nonce[:])[:12]
	pk := vmessKDF(s.cmdKey[:], []byte("VMess Header AEAD Key"), aid[:], nonce[:])[:16]
	pi := vmessKDF(s.cmdKey[:], []byte("VMess Header AEAD Nonce"), aid[:], nonce[:])[:12]
	out := append([]byte{}, aid[:]...)
	out = gcm(lk).Seal(out, li, binary.BigEndian.AppendUint16(nil, uint16(len(b))), aid[:])
	out = append(out, nonce[:]...)
	return gcm(pk).Seal(out, pi, b, aid[:])
}

func (s *vmessSess) readResp(r io.Reader) error {
	le := make([]byte, 18)
	if _, err := io.ReadFull(r, le); err != nil {
		return err
	}
	lk := vmessKDF(s.respKey, []byte("AEAD Resp Header Len Key"))[:16]
	li := vmessKDF(s.respIV, []byte("AEAD Resp Header Len IV"))[:12]
	l, err := gcm(lk).Open(nil, li, le, nil)
	if err != nil {
		return errors.New("VMess: wrong response (check UUID / server time)")
	}
	n := int(binary.BigEndian.Uint16(l))
	pe := make([]byte, n+16)
	if _, err := io.ReadFull(r, pe); err != nil {
		return err
	}
	pk := vmessKDF(s.respKey, []byte("AEAD Resp Header Key"))[:16]
	pi := vmessKDF(s.respIV, []byte("AEAD Resp Header IV"))[:12]
	h, err := gcm(pk).Open(nil, pi, pe, nil)
	if err != nil || len(h) < 1 || h[0] != s.respV {
		return errors.New("VMess: wrong response (check UUID / server time)")
	}
	return nil
}

const vmessChunk = 8192

type vmessConn struct {
	net.Conn
	s      *vmessSess
	packet bool

	wmu  sync.Mutex
	wa   cipher.AEAD
	wn   [12]byte
	wcnt uint16
	wbuf []byte

	rmu  sync.Mutex
	ra   cipher.AEAD
	rn   [12]byte
	rcnt uint16
	rhdr bool
	rbuf []byte
	rpos int
	reof bool
}

func newVmessConn(c net.Conn, s *vmessSess, packet bool) *vmessConn {
	v := &vmessConn{Conn: c, s: s, packet: packet, wa: gcm(s.reqKey[:]), ra: gcm(s.respKey)}
	copy(v.wn[:], s.reqIV[:12])
	copy(v.rn[:], s.respIV[:12])
	return v
}

func (v *vmessConn) chunk(p []byte) error {
	binary.BigEndian.PutUint16(v.wn[:2], v.wcnt)
	v.wcnt++
	v.wbuf = v.wbuf[:0]
	v.wbuf = binary.BigEndian.AppendUint16(v.wbuf, uint16(len(p)+16))
	v.wbuf = v.wa.Seal(v.wbuf, v.wn[:], p, nil)
	_, err := v.Conn.Write(v.wbuf)
	return err
}

func (v *vmessConn) Write(p []byte) (int, error) {
	v.wmu.Lock()
	defer v.wmu.Unlock()
	if v.packet {
		if err := v.chunk(p); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	n := 0
	for n < len(p) {
		m := len(p) - n
		if m > vmessChunk {
			m = vmessChunk
		}
		if err := v.chunk(p[n : n+m]); err != nil {
			return n, err
		}
		n += m
	}
	return n, nil
}

func (v *vmessConn) next() ([]byte, error) {
	if !v.rhdr {
		v.rhdr = true
		if err := v.s.readResp(v.Conn); err != nil {
			return nil, err
		}
	}
	if v.reof {
		return nil, io.EOF
	}
	var lb [2]byte
	if _, err := io.ReadFull(v.Conn, lb[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(lb[:]))
	if n < 16 {
		return nil, errors.New("VMess: bad chunk")
	}
	c := make([]byte, n)
	if _, err := io.ReadFull(v.Conn, c); err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint16(v.rn[:2], v.rcnt)
	v.rcnt++
	p, err := v.ra.Open(c[:0], v.rn[:], c, nil)
	if err != nil {
		return nil, errors.New("VMess: bad chunk")
	}
	if len(p) == 0 {
		v.reof = true
		return nil, io.EOF
	}
	return p, nil
}

func (v *vmessConn) Read(b []byte) (int, error) {
	v.rmu.Lock()
	defer v.rmu.Unlock()
	for v.rpos >= len(v.rbuf) {
		p, err := v.next()
		if err != nil {
			return 0, err
		}
		v.rbuf, v.rpos = p, 0
	}
	n := copy(b, v.rbuf[v.rpos:])
	v.rpos += n
	return n, nil
}

func (v *vmessConn) readPacket() ([]byte, error) {
	v.rmu.Lock()
	defer v.rmu.Unlock()
	return v.next()
}

func (v *vmessConn) CloseWrite() error {
	v.wmu.Lock()
	v.chunk(nil)
	v.wmu.Unlock()
	return closeWrite(v.Conn)
}
