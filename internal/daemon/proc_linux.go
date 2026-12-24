package daemon

import (
	"os"
	"syscall"
)

func hevProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

func dieWithParent() {
	if os.Getenv("TT_WRAPPED") != "1" {
		return
	}
	const prSetPdeathsig = 1
	syscall.RawSyscall(syscall.SYS_PRCTL, prSetPdeathsig, uintptr(syscall.SIGTERM), 0)
	if os.Getppid() == 1 {
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}
}
