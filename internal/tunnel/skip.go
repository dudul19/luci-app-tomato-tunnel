package tunnel

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/logx"
)

type skipConn struct {
	net.Conn
	br       *bufio.Reader
	enhanced bool
	mu       sync.Mutex
	done     atomic.Bool
	wrote    atomic.Bool
	rd       time.Time
	replies  []string
	err      error
	log      *logx.Logger
}

func newSkipConn(c net.Conn, enhanced bool) *skipConn {
	return &skipConn{Conn: c, br: bufio.NewReaderSize(c, 16*1024), enhanced: enhanced}
}

const maxSkip = 64 * 1024

var replyWait = 3 * time.Second

var errNoBanner = errors.New("no SSH banner from server (payload rejected?)")

func banner(b []byte) int {
	for _, v := range [][]byte{[]byte("SSH-2.0-"), []byte("SSH-1.99-")} {
		if i := bytes.Index(b, v); i >= 0 {
			return i
		}
	}
	return -1
}

func (s *skipConn) noBanner(err error) error {
	if len(s.replies) > 0 {
		return fmt.Errorf("%w · server replied %s", errNoBanner, strings.Join(s.replies, " → "))
	}
	return err
}

func (s *skipConn) advance(early bool) error {
	skipped := 0
	for {
		head, err := s.br.Peek(5)
		if err != nil {
			return s.noBanner(err)
		}
		if bytes.HasPrefix(head, []byte("SSH-")) {
			s.done.Store(true)
			return nil
		}
		if bytes.Equal(head, []byte("HTTP/")) {
			n, status, err := s.dropHeaders()
			if err != nil {
				return err
			}
			s.replies = append(s.replies, status)
			if s.log != nil {
				if strings.Contains(status, " 101 ") || strings.Contains(status, " 200 ") {
					s.log.Okf("http", "Response: %s", status)
				} else {
					s.log.Warnf("http", "Response: %s", status)
				}
			}
			skipped += n
			if early && s.br.Buffered() == 0 {
				return nil
			}
		} else {
			buf, _ := s.br.Peek(s.br.Buffered())
			nl := bytes.IndexByte(buf, '\n')
			switch i := banner(buf); {
			case i > 0 && (nl < 0 || i < nl):
				s.br.Discard(i)
				skipped += i
			case nl >= 0:
				s.br.Discard(nl + 1)
				skipped += nl + 1
			default:
				if len(buf) >= 4096 {
					k := len(buf) - 8
					s.br.Discard(k)
					skipped += k
				}
				if _, err := s.br.Peek(s.br.Buffered() + 1); err != nil {
					return s.noBanner(err)
				}
			}
		}
		if skipped > maxSkip {
			return s.noBanner(errNoBanner)
		}
	}
}

func (s *skipConn) dropHeaders() (int, string, error) {
	total := 0
	status := ""
	for {
		line, err := s.br.ReadString('\n')
		total += len(line)
		if err != nil {
			return total, status, err
		}
		if status == "" {
			status = strings.TrimSpace(line)
		}
		if strings.TrimRight(line, "\r\n") == "" {
			return total, status, nil
		}
		if total > maxSkip {
			return total, status, errNoBanner
		}
	}
}

func (s *skipConn) SetDeadline(t time.Time) error {
	s.mu.Lock()
	s.rd = t
	s.mu.Unlock()
	return s.Conn.SetDeadline(t)
}

func (s *skipConn) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	s.rd = t
	s.mu.Unlock()
	return s.Conn.SetReadDeadline(t)
}

func (s *skipConn) Read(p []byte) (int, error) {
	if !s.done.Load() {
		s.mu.Lock()
		if s.err == nil && !s.done.Load() {
			s.err = s.advance(false)
		}
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return 0, err
		}
	}
	return s.br.Read(p)
}

func (s *skipConn) Write(p []byte) (int, error) {
	if !s.wrote.Load() {
		s.mu.Lock()
		if !s.wrote.Load() {
			s.wrote.Store(true)
			s.waitReply()
		}
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return 0, err
		}
	}
	return s.Conn.Write(p)
}

func (s *skipConn) waitReply() {
	if s.err != nil || s.done.Load() {
		return
	}
	dl := time.Now().Add(replyWait)
	if !s.rd.IsZero() && s.rd.Before(dl) {
		dl = s.rd
	}
	s.Conn.SetReadDeadline(dl)
	_, err := s.br.Peek(1)
	s.Conn.SetReadDeadline(s.rd)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() && (s.rd.IsZero() || time.Now().Before(s.rd)) {
			return
		}
		s.err = s.noBanner(err)
		return
	}
	s.err = s.advance(true)
}
