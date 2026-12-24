package toolerror

import (
	"context"
	"time"
)

// writeTimeout bounds the detached background write so a stalled connection
// can't leak a goroutine indefinitely (mirrors oraclemiss.MissRecorder).
const writeTimeout = 5 * time.Second

// Recorder persists tool-execution errors asynchronously so telemetry can
// never affect or slow down the real HTTP response it was captured from.
type Recorder struct {
	writer Writer
}

// NewRecorder wires a Recorder. A nil writer makes Record a safe no-op.
func NewRecorder(writer Writer) *Recorder {
	return &Recorder{writer: writer}
}

// Record fires a best-effort background write for one failing tool call. The
// write runs fully detached from the caller (same pattern as
// MissRecorder.RecordIfMiss) so the HTTP response completing or its
// connection closing can never cancel it mid-flight, and any panic inside
// the goroutine is swallowed — telemetry must never break a real request.
func (r *Recorder) Record(toolName, workspaceID string, statusCode int, errorMessage string) {
	if r == nil || r.writer == nil || toolName == "" {
		return
	}
	go func() {
		defer func() { _ = recover() }()
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		defer cancel()
		_ = r.writer.SaveError(ctx, ToolError{
			ToolName:     toolName,
			WorkspaceID:  workspaceID,
			StatusCode:   statusCode,
			ErrorMessage: errorMessage,
			OccurredAt:   time.Now().UTC(),
		})
	}()
}
