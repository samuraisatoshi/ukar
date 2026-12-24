//go:build !windows

package swarminfra

import (
	"context"
	"fmt"
	"syscall"
)

// KillPID sends SIGKILL directly to pid — the fallback for processes that
// survive tmux kill-server (observed empirically: Claude Code's own process
// does not always die on the SIGHUP tmux sends its panes on shutdown). ESRCH
// (no such process) is success (idempotent).
func (OSTeammateKiller) KillPID(_ context.Context, pid int) error {
	if pid <= 0 {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		if err == syscall.ESRCH {
			return nil
		}
		return fmt.Errorf("kill -9 %d: %w", pid, err)
	}
	return nil
}

