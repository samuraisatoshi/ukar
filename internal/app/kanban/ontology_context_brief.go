package kbapp

import (
	"context"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

const ontologyContextMaxHits = 4

func ontologyContextBrief(ctx context.Context, c kanban.Card, port OntologyContextPort) string {
	if port == nil || c.WorkspaceID == "" {
		return ""
	}
	brief, err := port.QueryBrief(ctx, c.WorkspaceID, c.Title, c.Description, ontologyContextMaxHits)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(brief)
}

func appendAdvisory(existing, extra string) string {
	if extra == "" {
		return existing
	}
	if existing == "" {
		return extra
	}
	return existing + " | " + extra
}
