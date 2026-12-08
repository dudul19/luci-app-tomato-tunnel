package daemon

import (
	"os"
	"syscall"
)

func hevProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

// dieWithParent asks the kernel for SIGTERM when the procd wrapper
// (/usr/libexec/tomato-tunnel/run) goes away, so a killed wrapper can never
// leave an orphan daemon behind. Only done when that wrapper started us.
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
