package kbapp

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// EpicService implements epic lifecycle use cases, enforcing the single
// in_progress invariant (G-1) on Start and the human-actor requirement on
// Approve.
type EpicService struct {
	repo        kanban.EpicRepo
	clock       kanban.Clock
	workspaceID string
	onto        OntologyEmitter
}

// NewEpicService wires an EpicService.
func NewEpicService(repo kanban.EpicRepo, clock kanban.Clock) *EpicService {
	return &EpicService{repo: repo, clock: clock}
}

// WithOntology wires an optional ontology emitter bound to workspaceID.
func (s *EpicService) WithOntology(workspaceID string, onto OntologyEmitter) *EpicService {
	s.workspaceID = workspaceID
	s.onto = onto
	return s
}

func (s *EpicService) emitOntology(ctx context.Context, e kanban.Epic) {
	if s.onto == nil || s.workspaceID == "" {
		return
	}
	s.onto.EmitEpicOntology(ctx, s.workspaceID, e.ID, e.Title, e.Description, string(e.Status), EpicOntologyHints{})
}

// Create constructs and persists a backlog epic.
func (s *EpicService) Create(ctx context.Context, id, title, description string, priority kanban.Priority) (kanban.Epic, error) {
	e, err := kanban.NewEpic(id, title, description, priority, s.clock.Now())
	if err != nil {
		return kanban.Epic{}, err
	}
	if err := s.repo.SaveEpic(ctx, e); err != nil {
		return kanban.Epic{}, err
	}
	s.emitOntology(ctx, e)
	return e, nil
}

// Start moves a backlog epic to in_progress. It enforces governance rule G-1:
// at most one epic per workspace may be in_progress. Returns
// kanban.ErrEpicInProgress when another epic already holds that state, or
// kanban.ErrInvalidTransition when the epic is not in backlog.
func (s *EpicService) Start(ctx context.Context, id string) error {
	e, err := s.repo.GetEpic(ctx, id)
	if err != nil {
		return err
	}
	if !e.CanStart() {
		return kanban.ErrInvalidTransition
	}
	inProgress, err := s.repo.CountByStatus(ctx, kanban.EpicInProgress)
	if err != nil {
		return err
	}
	if inProgress > 0 {
		return kanban.ErrEpicInProgress
	}
	e.Status = kanban.EpicInProgress
	e.StartedAt = s.clock.Now()
	return s.repo.SaveEpic(ctx, e)
}

// Complete moves an in_progress epic to pending_approval. Returns
// kanban.ErrInvalidTransition when the epic is not in_progress.
func (s *EpicService) Complete(ctx context.Context, id string) error {
	e, err := s.repo.GetEpic(ctx, id)
	if err != nil {
		return err
	}
	if !e.CanComplete() {
		return kanban.ErrInvalidTransition
	}
	e.Status = kanban.EpicPendingApproval
	if err := s.repo.SaveEpic(ctx, e); err != nil {
		return err
	}
	s.emitOntology(ctx, e)
	return nil
}

// Get returns the epic by ID. Returns kanban.ErrNotFound when absent.
func (s *EpicService) Get(ctx context.Context, id string) (kanban.Epic, error) {
	return s.repo.GetEpic(ctx, id)
}

// Update applies a partial update to the epic's mutable fields (title,
// description, priority). Only fields with non-empty/non-zero values are
// replaced; existing values are preserved when the argument is the zero value.
func (s *EpicService) Update(ctx context.Context, id, title, description string, priority kanban.Priority) error {
	e, err := s.repo.GetEpic(ctx, id)
	if err != nil {
		return err
	}
	if title != "" {
		e.Title = title
	}
	if description != "" {
		e.Description = description
	}
	if priority != "" {
		if !priority.Valid() {
			return kanban.ErrInvalidPriority
		}
		e.Priority = priority
	}
	if err := s.repo.SaveEpic(ctx, e); err != nil {
		return err
	}
	s.emitOntology(ctx, e)
	return nil
}

// Delete permanently removes the epic by ID. Returns kanban.ErrNotFound when
// the epic does not exist.
func (s *EpicService) Delete(ctx context.Context, id string) error {
	return s.repo.DeleteEpic(ctx, id)
}

// Approve moves a pending_approval epic to done. Approval is a human-only
// action: byHuman MUST be true, otherwise kanban.ErrApprovalRequired is
// returned and the epic is left untouched. Agents never self-approve epics.
func (s *EpicService) Approve(ctx context.Context, id string, byHuman bool) error {
	if !byHuman {
		return kanban.ErrApprovalRequired
	}
	e, err := s.repo.GetEpic(ctx, id)
	if err != nil {
		return err
	}
	if !e.CanApprove() {
		return kanban.ErrInvalidTransition
	}
	e.Status = kanban.EpicDone
	e.ApprovedAt = s.clock.Now()
	if err := s.repo.SaveEpic(ctx, e); err != nil {
		return err
	}
	s.emitOntology(ctx, e)
	return nil
}

// Pause moves an in_progress epic back to backlog without completing or
// discarding it, releasing the G-1 slot for another epic. Cards and the
// epic's own ID are left untouched; the pause is recorded as a "paused_at"
// RFC3339 timestamp in Metadata rather than a new field, since the epic's
// shape otherwise collapses back to an ordinary backlog epic — CanStart
// already accepts it from there, so epic-start resumes a paused epic with
// no special-casing. Returns kanban.ErrInvalidTransition when the epic is
// not in_progress.
func (s *EpicService) Pause(ctx context.Context, id string) error {
	e, err := s.repo.GetEpic(ctx, id)
	if err != nil {
		return err
	}
	if !e.CanPause() {
		return kanban.ErrInvalidTransition
	}
	e.Status = kanban.EpicBacklog
	if e.Metadata == nil {
		e.Metadata = map[string]string{}
	}
	e.Metadata["paused_at"] = s.clock.Now().Format(time.RFC3339)
	return s.repo.SaveEpic(ctx, e)
}
