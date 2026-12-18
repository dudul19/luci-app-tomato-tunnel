package xnative

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"strings"
)

func (c *Client) tlsConfig(alpn ...string) *tls.Config {
	cfg := &tls.Config{ServerName: c.cfg.SNI, InsecureSkipVerify: true, NextProtos: alpn, MinVersion: tls.VersionTLS12}
	pin := strings.ToLower(strings.ReplaceAll(c.cfg.PinSHA256, ":", ""))
	insecure, name := c.cfg.Insecure, c.cfg.VerifyName
	if name == "" {
		name = c.cfg.SNI
	}
	cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errors.New("no certificate")
		}
		if pin != "" {
			ok := false
			for _, r := range raw {
				s := sha256.Sum256(r)
				if strings.Contains(pin, hex.EncodeToString(s[:])) {
					ok = true
				}
			}
			if !ok {
				return errors.New("certificate does not match the pinned SHA-256")
			}
			return nil
		}
		if insecure {
			return nil
		}
		certs := make([]*x509.Certificate, 0, len(raw))
		for _, r := range raw {
			ct, err := x509.ParseCertificate(r)
			if err != nil {
				return err
			}
			certs = append(certs, ct)
		}
		inter := x509.NewCertPool()
		for _, ct := range certs[1:] {
			inter.AddCert(ct)
		}
		_, err := certs[0].Verify(x509.VerifyOptions{DNSName: name, Intermediates: inter})
		return err
	}
	return cfg
}

func (c *Client) dialTLS(ctx context.Context, alpn ...string) (net.Conn, error) {
	raw, err := c.cfg.Dial(ctx)
	if err != nil {
		return nil, err
	}
	if !c.cfg.TLS {
		return raw, nil
	}
	t := tls.Client(raw, c.tlsConfig(alpn...))
	if err := t.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, tlsErr(err)
	}
	return t, nil
}

func tlsErr(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "certificate"):
		return errors.New("TLS: " + s + " (turn on Allow insecure for a bug host SNI)")
	case strings.Contains(s, "EOF") || strings.Contains(s, "reset"):
		return errors.New("TLS: the server closed the connection (check SNI and port)")
	}
	return errors.New("TLS: " + s)
}
