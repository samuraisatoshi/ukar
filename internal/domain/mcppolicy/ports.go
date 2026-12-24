package mcppolicy

import (
	"context"
	"time"
)

// RefPutter persists full tool output before capping and returns its ref URI.
type RefPutter interface {
	Put(ctx context.Context, workspaceID, kind, text string) (string, error)
}

// EpochReader returns the current compaction or invalidation epoch for sessionID.
type EpochReader interface {
	Read(sessionID string) int
}

// TelemetryEvent summarizes one policy-mediated tool call.
type TelemetryEvent struct {
	Timestamp time.Time
	Tool      string
	Class     ToolClass
	Profile   ToolProfile
	Bytes     int
	Tokens    int
	Deduped   bool
	Truncated bool
	RefFailed bool
	IsError   bool
	SessionID string
	Duration  time.Duration
}

// TelemetrySink records policy telemetry events and oversized error bodies.
type TelemetrySink interface {
	Write(event TelemetryEvent)
	LogError(tool, sessionID, text string)
}
