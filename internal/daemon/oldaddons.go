package daemon

import (
	"context"
	"io"
	"time"

	"github.com/dudul19/tomato-tunnel/internal/logx"
	"github.com/dudul19/tomato-tunnel/internal/update"
)

func removeOldAddons(ctx context.Context, log *logx.Logger) {
	removeOld(ctx, log, update.OldXrayInstalled, update.RemoveOldXray,
		"Removed the old Xray add-on: Xray is built in since 1.9.0",
		"The old Xray add-on (tomato-tunnel-xray) is not needed any more; remove it in System, Software")
	removeOld(ctx, log, update.OldZashInstalled, update.RemoveOldZash,
		"Removed the old Zashboard add-on: Zashboard is built in since 1.9.0",
		"The old Zashboard add-on (tomato-tunnel-zashboard) is not needed any more; remove it in System, Software")
}

func removeOld(ctx context.Context, log *logx.Logger, has func() bool, remove func(io.Writer) error, done, warn string) {
	if !has() {
		return
	}
	for try := 0; try < 3; try++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
		if !has() {
			return
		}
		if err := remove(io.Discard); err == nil {
			log.Infof("update", "%s", done)
			return
		}
	}
	log.Warnf("update", "%s", warn)
}
