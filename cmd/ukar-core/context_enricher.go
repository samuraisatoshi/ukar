package main

import (
	"context"
	"fmt"
	"strings"

	ctxapp "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// ctxEnricherAdapter implements vaulthttp.ContextEnricher using the context
// session and note services. Appends structured sections to handoff content.
type ctxEnricherAdapter struct {
	sessions *ctxapp.SessionService
	notes    *ctxapp.NoteService
}

func newCtxEnricherAdapter(sessions *ctxapp.SessionService, notes *ctxapp.NoteService) *ctxEnricherAdapter {
	return &ctxEnricherAdapter{sessions: sessions, notes: notes}
}

// EnrichHandoff builds a markdown summary of checkpoints, notes, and pending todos
// for the given session/workspace. Returns empty string on any error (fail-open).
func (a *ctxEnricherAdapter) EnrichHandoff(ctx context.Context, sessionID, workspaceID string) string {
	var sb strings.Builder

	cps, err := a.sessions.ListCheckpoints(ctx, sessionID)
	if err == nil && len(cps) > 0 {
		sb.WriteString("\n## Session Checkpoints\n")
		for _, cp := range cps {
			line := fmt.Sprintf("%d. %s", cp.Sequence, cp.Content)
			if cp.CurrentAction != "" {
				line += fmt.Sprintf(" (action: %s)", cp.CurrentAction)
			}
			sb.WriteString(line + "\n")
		}
	}

	if workspaceID != "" {
		allNotes, noteErr := a.notes.SearchContext(ctx, workspaceID, "", ctxdomain.SearchOpts{})
		if noteErr == nil {
			var sessionNotes []ctxdomain.Note
			for _, n := range allNotes {
				if n.SessionID == sessionID {
					sessionNotes = append(sessionNotes, n)
				}
			}
			if len(sessionNotes) > 0 {
				sb.WriteString("\n## Session Notes\n")
				for _, n := range sessionNotes {
					sb.WriteString(fmt.Sprintf("- [%s] %s\n", n.Type, n.Content))
				}
			}
		}

		open := ctxdomain.TodoStatusOpen
		todos, todoErr := a.notes.ListTodos(ctx, workspaceID, &open)
		if todoErr == nil && len(todos) > 0 {
			sb.WriteString("\n## Pending Todos\n")
			for _, t := range todos {
				sb.WriteString(fmt.Sprintf("- [p%d] %s\n", t.Priority, t.Content))
			}
		}
	}

	return sb.String()
}
