package memory

import (
	"context"
	"time"
)

type ActivationEvent struct {
	ID         string
	SessionID  string
	CardID     string
	KBEntryIDs []string
	Outcome    string
	CreatedAt  time.Time
}

type ActivationLogger interface {
	Log(ctx context.Context, e *ActivationEvent) error
}
