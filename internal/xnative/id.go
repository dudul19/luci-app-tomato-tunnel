package xnative

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strings"
)

func ParseID(s string) ([16]byte, error) {
	var u [16]byte
	s = strings.TrimSpace(s)
	h := strings.ReplaceAll(s, "-", "")
	if len(h) == 32 {
		if b, err := hex.DecodeString(h); err == nil {
			copy(u[:], b)
			return u, nil
		}
	}
	if len(s) == 0 || len(s) > 30 {
		return u, errors.New("invalid UUID")
	}
	m := sha1.New()
	m.Write(u[:])
	m.Write([]byte(s))
	sum := m.Sum(nil)[:16]
	sum[6] = sum[6]&0x0f | 5<<4
	sum[8] = sum[8]&0x3f | 0x80
	copy(u[:], sum)
	return u, nil
}
