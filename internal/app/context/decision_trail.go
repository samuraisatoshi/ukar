package context

import (
	"context"
	"fmt"
	"strings"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// DecisionTrail projects a workspace session's lifecycle, notes, and checkpoints into TSV.
func DecisionTrail(
	ctx context.Context,
	sessions ctxdomain.SessionRepository,
	checkpoints ctxdomain.CheckpointRepository,
	notes ctxdomain.NoteRepository,
	workspaceID, sessionID string,
) (ctxdomain.DecisionTrail, error) {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: workspace_id is required")
	}

	sid := strings.TrimSpace(sessionID)
	var sess ctxdomain.Session
	if sid == "" {
		active, err := sessions.FindActive(ctx, ws)
		if err != nil {
			return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: find active: %w", err)
		}
		if active != nil {
			sess = *active
		} else {
			list, err := sessions.List(ctx, ws)
			if err != nil {
				return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: list sessions: %w", err)
			}
			if len(list) == 0 {
				return ctxdomain.DecisionTrail{}, ctxdomain.ErrSessionNotFound
			}
			sess = list[0]
		}
	} else {
		found, err := sessions.FindByID(ctx, sid)
		if err != nil {
			return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: find session: %w", err)
		}
		// Fail closed on cross-workspace session lookups.
		if found.WorkspaceID != ws {
			return ctxdomain.DecisionTrail{}, ctxdomain.ErrSessionNotFound
		}
		sess = found
	}

	cps, err := checkpoints.ListBySession(ctx, sess.ID)
	if err != nil {
		return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: list checkpoints: %w", err)
	}
	allNotes, err := notes.Search(ctx, ws, "", ctxdomain.SearchOpts{})
	if err != nil {
		return ctxdomain.DecisionTrail{}, fmt.Errorf("decision_trail: list notes: %w", err)
	}
	filtered := make([]ctxdomain.Note, 0)
	for _, n := range allNotes {
		if n.SessionID == sess.ID {
			filtered = append(filtered, n)
		}
	}
	return ctxdomain.BuildDecisionTrail(sess, filtered, cps), nil
}

// Repositories exposes the underlying session and checkpoint repositories for read-only projections.
func (s *SessionService) Repositories() (ctxdomain.SessionRepository, ctxdomain.CheckpointRepository) {
	return s.sessions, s.checkpoints
}

// NoteRepository exposes the underlying note repository for read-only projections.
func (s *NoteService) NoteRepository() ctxdomain.NoteRepository {
	return s.notes
}
