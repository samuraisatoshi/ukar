//go:build windows

package swarminfra

import (
	"context"
	"fmt"
)

// KillPID has no Windows implementation: swarm/tmux teammates are Unix-only
// by design (see the package doc in teammate_killer.go) — tmux itself has no
// native Windows story, so there is nothing for this to fall back to. This
// stub exists solely so the package (and windows/amd64 cross-compiles of
// ukar-core, e.g. scripts/package.sh) keeps building; callers on Windows get
// a clear error instead of a silent no-op.
func (OSTeammateKiller) KillPID(_ context.Context, pid int) error {
	return fmt.Errorf("swarm teammate kill by PID (%d) is not supported on windows: swarm/tmux teammates require a Unix host", pid)
}
