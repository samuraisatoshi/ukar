package swarm

import (
	"errors"
	"fmt"
	"strings"
)

// RuntimeKind identifies the worker execution runtime backing a swarm worker.
type RuntimeKind string

const (
	RuntimeNative   RuntimeKind = "native"
	RuntimeOpenCode RuntimeKind = "opencode"
	RuntimeACP      RuntimeKind = "acp"
	RuntimeCLI      RuntimeKind = "cli"
	RuntimeRemote   RuntimeKind = "remote"
)

// PoolKind identifies whether a worker consumes shared local GPU memory or cloud capacity.
type PoolKind string

const (
	PoolCloud PoolKind = "cloud"
	PoolLocal PoolKind = "local"
)

// Sentinel errors for runtime routing and local concurrency control.
var (
	// ErrUnsupportedRuntime is returned when a caller requests an unknown runtime.
	ErrUnsupportedRuntime = errors.New("swarm: unsupported runtime")

	// ErrLocalPoolFull is returned when all local GPU worker slots are occupied.
	ErrLocalPoolFull = errors.New("swarm: local concurrency pool is full")
)

// Valid reports whether k is a supported swarm runtime kind.
func (k RuntimeKind) Valid() bool {
	switch k {
	case RuntimeNative, RuntimeOpenCode, RuntimeACP, RuntimeCLI, RuntimeRemote:
		return true
	}
	return false
}

// NormalizeRuntimeKind normalizes raw runtime text; empty maps to RuntimeOpenCode.
// Aliases "native-subagent" and "native_subagent" map to RuntimeNative.
func NormalizeRuntimeKind(raw string) (RuntimeKind, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return RuntimeOpenCode, nil
	}
	if v == "native-subagent" || v == "native_subagent" {
		return RuntimeNative, nil
	}
	k := RuntimeKind(v)
	if !k.Valid() {
		return "", fmt.Errorf("%w: %q", ErrUnsupportedRuntime, raw)
	}
	return k, nil
}

// Valid reports whether p is a supported pool kind.
func (p PoolKind) Valid() bool {
	return p == PoolCloud || p == PoolLocal
}

// InferPoolKind classifies a worker into PoolLocal when its provider routes to
// local unified-memory inference (Magnitude, Ollama, or local-*). Otherwise PoolCloud.
func InferPoolKind(rt RuntimeKind, providerID string) PoolKind {
	p := strings.ToLower(strings.TrimSpace(providerID))
	switch {
	case p == "magnitude", p == "ollama", p == "local", strings.HasPrefix(p, "local-"):
		return PoolLocal
	case rt == RuntimeRemote:
		return PoolCloud
	default:
		return PoolCloud
	}
}
