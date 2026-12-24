package kbapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ReassignService is the application use case for re-stamping the workspace of a
// tree of kanban entities (EP-066 W2 / CD-685). It enforces request invariants
// and delegates the atomic move to the WorkspaceReassigner port. Following the
// DIP layering rule of this package it depends only on internal/domain/kanban.
type ReassignService struct {
	reassigner kanban.WorkspaceReassigner
}

// NewReassignService wires a ReassignService over a WorkspaceReassigner.
func NewReassignService(reassigner kanban.WorkspaceReassigner) *ReassignService {
	return &ReassignService{reassigner: reassigner}
}

// Reassign moves the listed epics, sprints and cards from source to target. It
// rejects empty workspace ids, an identical source/target, and an empty tree
// before delegating; the port validates that the target workspace is registered
// and performs the move atomically. Returns the per-kind counts re-stamped.
func (s *ReassignService) Reassign(
	ctx context.Context,
	source, target string,
	epicIDs, sprintIDs, cardIDs []string,
) (kanban.ReassignResult, error) {
	if source == "" || target == "" {
		return kanban.ReassignResult{}, fmt.Errorf("reassign: source and target workspace are required")
	}
	if source == target {
		return kanban.ReassignResult{}, fmt.Errorf("reassign: source and target workspace must differ")
	}
	if len(epicIDs)+len(sprintIDs)+len(cardIDs) == 0 {
		return kanban.ReassignResult{}, fmt.Errorf("reassign: at least one epic, sprint or card id is required")
	}
	return s.reassigner.ReassignTree(ctx, source, target, epicIDs, sprintIDs, cardIDs)
}

