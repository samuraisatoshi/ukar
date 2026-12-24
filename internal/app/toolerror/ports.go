// Package toolerror implements the CD-ORACLE-ERROR-CONSULT telemetry:
// every 4xx/5xx response from a /tools/* call is recorded (never blocking or
// altering the original response), feeding oracle.tool-error-report — the
// same telemetry-only shape as oraclemiss's miss-recording (EP-106 W1).
package toolerror

import (
	"context"
	"time"
)

// ToolError is one captured failing tool call.
type ToolError struct {
	ToolName     string
	WorkspaceID  string
	StatusCode   int
	ErrorMessage string
	OccurredAt   time.Time
}

// Writer persists a ToolError.
type Writer interface {
	SaveError(ctx context.Context, e ToolError) error
}

// Lister returns every recorded ToolError for reporting.
type Lister interface {
	ListErrors(ctx context.Context) ([]ToolError, error)
}
