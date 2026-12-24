package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	swarmWorkerTimeoutEnv     = "UKAR_SWARM_WORKER_TIMEOUT"
	defaultSwarmWorkerTimeout = 45 * time.Minute
	// swarmSessionPoll is the interval of the active list poll of a worker session.
	swarmSessionPoll = time.Second
)

// parseSwarmWorkerTimeout reads the time limit of one swarm worker. Empty gives
// the default; a value that is not a positive Go duration is a startup error.
func parseSwarmWorkerTimeout(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(swarmWorkerTimeoutEnv))
	if raw == "" {
		return defaultSwarmWorkerTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a duration (example: 45m): %w", swarmWorkerTimeoutEnv, raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s=%q must be greater than zero", swarmWorkerTimeoutEnv, raw)
	}
	return d, nil
}
