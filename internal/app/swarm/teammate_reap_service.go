// Package swarmapp — TeammateReapService (CD-SWARM-TEAMMATE-REAP): force-kills
// registered swarm-teammate fleets (tmux session + top-level `claude` CLI
// PIDs) past an age threshold. The registry row IS the only record of these
// OS resources — Claude Code exposes no listing API for TeamCreate teammates
// (unlike `claude agents --json` for --background sessions) — so reaping here
// means actually sending kill signals, not just clearing a database row (the
// envregistry.Registry.Reap counterpart for worktree rows only
// ever removes the durable row, by design — the container/checkout is torn
// down separately, by environment.manage/worktree.manage).
package swarmapp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
)

// TeammateKiller sends the actual kill signals behind a registered teammate
// fleet. Defined as a port (not inlined exec.Command calls) so tests can
// inject a fake instead of touching real OS processes — mirrors
// agentregistry.commandRunner's rationale.
type TeammateKiller interface {
	// KillTmuxSession kills the named tmux server. A session that no longer
	// exists is success (idempotent), not an error.
	KillTmuxSession(ctx context.Context, session string) error
	// KillPID sends SIGKILL to pid. A process that no longer exists is
	// success (idempotent), not an error.
	KillPID(ctx context.Context, pid int) error
}

// TeammateReapService reaps envregistry.KindSwarmTeammate rows.
type TeammateReapService struct {
	reg    *envregistry.Registry
	killer TeammateKiller
}

// NewTeammateReapService constructs a TeammateReapService.
func NewTeammateReapService(reg *envregistry.Registry, killer TeammateKiller) *TeammateReapService {
	return &TeammateReapService{reg: reg, killer: killer}
}

// Reap kills every registered teammate fleet whose last_seen is older than
// olderThan (zero means "all, regardless of age" — the same "no age filter"
// convention as envregistry.Filter.MinAge), then forgets its registry row.
// Continues past a single fleet's kill errors so one stuck fleet cannot block
// every other reap in the same call; every error is joined into the return.
func (s *TeammateReapService) Reap(ctx context.Context, olderThan time.Duration) ([]string, error) {
	fleets := s.reg.List(envregistry.Filter{Kind: envregistry.KindSwarmTeammate, MinAge: olderThan})

	var reaped []string
	var errs []error
	for _, f := range fleets {
		if err := s.killer.KillTmuxSession(ctx, f.EnvID); err != nil {
			errs = append(errs, err)
		}
		for _, pidStr := range strings.Split(f.Path, ",") {
			pid, convErr := strconv.Atoi(strings.TrimSpace(pidStr))
			if convErr != nil || pid <= 0 {
				continue
			}
			if err := s.killer.KillPID(ctx, pid); err != nil {
				errs = append(errs, err)
			}
		}
		s.reg.Forget(f.EnvID)
		reaped = append(reaped, f.EnvID)
	}
	return reaped, errors.Join(errs...)
}
