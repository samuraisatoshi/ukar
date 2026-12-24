// Package swarminfra — OSTeammateKiller (CD-SWARM-TEAMMATE-REAP): kills a
// swarm-teammate fleet's tmux session and top-level PIDs via the real tmux
// binary and direct SIGKILL. Unix-only by nature: tmux itself has no native
// Windows story, matching every other swarm/tmux code path already in this
// repo (.claude/commands/swarm-start.md, dev/run.sh's lsof/tmux usage).
//
// KillPID is split into teammate_killer_unix.go (//go:build !windows, the
// real syscall.Kill implementation) and teammate_killer_windows.go
// (//go:build windows, a documented "not supported" stub) — syscall.Kill
// doesn't exist on Windows, and this file must stay compilable on every
// GOOS since scripts/package.sh cross-builds windows/amd64 in the same run.
package swarminfra

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// OSTeammateKiller implements swarmapp.TeammateKiller.
type OSTeammateKiller struct{}

var _ swarmapp.TeammateKiller = OSTeammateKiller{}

// NewOSTeammateKiller constructs an OSTeammateKiller.
func NewOSTeammateKiller() OSTeammateKiller { return OSTeammateKiller{} }

// KillTmuxSession runs `tmux -L <session> kill-server`. tmux exits non-zero
// with "no server running on ..." when the session is already gone — treated
// as success (idempotent), matching swarmapp.TeammateKiller's contract.
func (OSTeammateKiller) KillTmuxSession(ctx context.Context, session string) error {
	if session == "" {
		return nil
	}
	out, err := exec.CommandContext(ctx, "tmux", "-L", session, "kill-server").CombinedOutput()
	if err == nil {
		return nil
	}
	// tmux reports a never-existed session two different ways depending on
	// whether the socket file itself exists: "no server running on <path>"
	// when it does (stale socket, dead server), or "error connecting to
	// <path> (No such file or directory)" when it never existed at all. Both
	// mean the same thing for reap purposes — nothing is running — so both
	// are idempotent success, not an error.
	lower := strings.ToLower(string(out))
	if strings.Contains(lower, "no server running") || strings.Contains(lower, "no such file or directory") {
		return nil
	}
	return fmt.Errorf("tmux kill-server -L %s: %s", session, strings.TrimSpace(string(out)))
}
