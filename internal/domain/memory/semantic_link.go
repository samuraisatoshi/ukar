package memory

import (
	"context"
	"time"
)

// ValidKinds lists all recognised semantic link kinds. TEXT column in PG — no migration for new kinds.
var ValidKinds = map[string]bool{
	"DISTILLED_FROM":   true,
	"REFINES":          true,
	"CONTRADICTS":      true,
	"PREREQUISITE_OF":  true,
	"SUPERSEDES":       true,
	"ADDRESSES":        true,
	"FIXES":            true,
	"CO_ACTIVATED":     true,
	"ESCALATED_TO":     true,
	"SYNTHESIZES":      true, // CD-935: community summary → KB entries it synthesises
}


type SemanticLink struct {
	ID              string
	WorkspaceID     string
	SourceType      string
	SourceID        string
	TargetType      string
	TargetID        string
	Kind            string
	Weight          float64
	ActivationCount int
	CreatedBy       string
	CreatedAt       time.Time
}

type SemanticLinkWriter interface {
	Save(ctx context.Context, l *SemanticLink) error
	UpdateWeight(ctx context.Context, id string, delta float64) error
}

type SemanticLinkReader interface {
	ListBySource(ctx context.Context, workspaceID, sourceType, sourceID string) ([]*SemanticLink, error)
	ListByTarget(ctx context.Context, workspaceID, targetType, targetID string) ([]*SemanticLink, error)
}
