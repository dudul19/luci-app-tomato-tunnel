//go:build unix

package changeip

import (
	"os"
	"path/filepath"
	"syscall"
)

var LockFile = "/var/lock/tomato-tunnel-changeip.lock"

func tryLock() (func(), bool) {
	os.MkdirAll(filepath.Dir(LockFile), 0755)
	f, err := os.OpenFile(LockFile, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return func() {}, true
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}
