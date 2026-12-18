package xnative

import (
	"crypto/sha256"
	"encoding/hex"
)

func trojanKey(pass string) []byte {
	h := sha256.Sum224([]byte(pass))
	return []byte(hex.EncodeToString(h[:]))
}

func trojanHeader(key []byte, cmd byte, a Addr) []byte {
	b := make([]byte, 0, 128)
	b = append(b, key...)
	b = append(b, '\r', '\n', cmd)
	b = a.socks(b)
	return append(b, '\r', '\n')
}
