package swarmapp

import "context"

// OpenCodeServerStarter provisions, idempotently once per run, the opencode
// serve process shared by every worker of a swarm run
// (EP-SWARM-OPENCODE-BACKEND). Injected as a port so swarmapp stays
// decoupled from process-supervision infrastructure (DIP) — the real
// implementation adapts *opencodeserve.Supervisor at the composition root.
type OpenCodeServerStarter interface {
	// EnsureServer returns the port/password of runID's opencode serve
	// process, starting one only if this is the first call for runID and
	// reusing the existing process for every subsequent call.
	EnsureServer(ctx context.Context, runID string) (port int, password string, err error)
}
