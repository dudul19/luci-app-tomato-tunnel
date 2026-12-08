//go:build unix

package changeip

import (
	"os"
	"path/filepath"
	"syscall"
)

// LockFile is shared by every process that can change the IP: the daemon,
// "tomato-tunnel changeip" started from LuCI while the tunnel is stopped, and
// the bot. Only one radio toggle runs at a time; a second request gets
// "already changing IP" instead of starting a parallel toggle.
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
