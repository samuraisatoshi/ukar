package ref

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CardTaskGetter is the narrow read port of the cardtask repository.
type CardTaskGetter interface {
	Get(ctx context.Context, taskID string) (cardtask.CardTask, error)
}

// CardGetter is the narrow read port of the card repository.
type CardGetter interface {
	GetCard(ctx context.Context, id string) (kanban.Card, error)
}

// splitPart splits <target>:<part> at the last colon.
func splitPart(id string) (target, part string, err error) {
	i := strings.LastIndex(id, ":")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("%w: id %q (want <id>:<part>)", ErrBadRef, id)
	}
	return id[:i], id[i+1:], nil
}

// CardTaskResolver serves ref:cardtask:<taskId>:report and ref:cardtask:<taskId>:contract.
type CardTaskResolver struct {
	repoFor func(workspaceID string) CardTaskGetter
}

// NewCardTaskResolver builds the resolver from a workspace-scoped repository factory.
func NewCardTaskResolver(repoFor func(workspaceID string) CardTaskGetter) *CardTaskResolver {
	return &CardTaskResolver{repoFor: repoFor}
}

// Kind returns "cardtask".
func (r *CardTaskResolver) Kind() string { return "cardtask" }

// Read pages the validation report or the indented contract JSON of one task.
func (r *CardTaskResolver) Read(ctx context.Context, scope Scope, id string, offset, limit int) (Chunk, error) {
	taskID, part, err := splitPart(id)
	if err != nil {
		return Chunk{}, err
	}
	if part != "report" && part != "contract" {
		return Chunk{}, fmt.Errorf("%w: cardtask part %q (want report or contract)", ErrBadRef, part)
	}
	t, err := r.repoFor(scope.WorkspaceID).Get(ctx, taskID)
	if errors.Is(err, cardtask.ErrNotFound) {
		return Chunk{}, fmt.Errorf("%w: cardtask %s in workspace %s", ErrUnknownRef, taskID, scope.WorkspaceID)
	}
	if err != nil {
		return Chunk{}, fmt.Errorf("ref: read cardtask %s: %w", taskID, err)
	}
	if part == "report" {
		if t.ValidationReport == "" {
			return Chunk{}, fmt.Errorf("%w: cardtask %s has no validation report", ErrUnknownRef, taskID)
		}
		return PageLines(t.ValidationReport, offset, limit)
	}
	b, err := json.MarshalIndent(t.Contract, "", "  ")
	if err != nil {
		return Chunk{}, fmt.Errorf("ref: encode contract of cardtask %s: %w", taskID, err)
	}
	return PageLines(string(b)+"\n", offset, limit)
}

// CardResolver serves ref:card:<cardId>:criteria and ref:card:<cardId>:description.
type CardResolver struct {
	repoFor func(workspaceID string) CardGetter
}

// NewCardResolver builds the resolver from a workspace-scoped repository factory.
func NewCardResolver(repoFor func(workspaceID string) CardGetter) *CardResolver {
	return &CardResolver{repoFor: repoFor}
}

// Kind returns "card".
func (r *CardResolver) Kind() string { return "card" }

// Read pages the criteria, one per line ("<index> [x] text" or "<index> [ ] text"), or the description text.
func (r *CardResolver) Read(ctx context.Context, scope Scope, id string, offset, limit int) (Chunk, error) {
	cardID, part, err := splitPart(id)
	if err != nil {
		return Chunk{}, err
	}
	if part != "criteria" && part != "description" {
		return Chunk{}, fmt.Errorf("%w: card part %q (want criteria or description)", ErrBadRef, part)
	}
	c, err := r.repoFor(scope.WorkspaceID).GetCard(ctx, cardID)
	if errors.Is(err, kanban.ErrNotFound) {
		return Chunk{}, fmt.Errorf("%w: card %s in workspace %s", ErrUnknownRef, cardID, scope.WorkspaceID)
	}
	if err != nil {
		return Chunk{}, fmt.Errorf("ref: read card %s: %w", cardID, err)
	}
	if part == "description" {
		if strings.TrimSpace(c.Description) == "" {
			return Chunk{}, fmt.Errorf("%w: card %s has no description", ErrUnknownRef, cardID)
		}
		return PageLines(c.Description, offset, limit)
	}
	var b strings.Builder
	flat := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	for i, cr := range c.Criteria {
		mark := " "
		if cr.Met {
			mark = "x"
		}
		fmt.Fprintf(&b, "%d [%s] %s\n", i, mark, flat.Replace(cr.Description))
	}
	return PageLines(b.String(), offset, limit)
}
