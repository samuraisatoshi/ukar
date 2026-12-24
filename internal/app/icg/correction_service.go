package icgapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// Graph corrections change the graph's record only, never a real cloud resource.
// Design: obsidian-vault/12-Scope-Docs/CD-ICG-MCP-CORRECTION-SURFACE.md.

const maxReasonLength = 500

// SetCorrectionStore wires the graph-correcting writes. Without it the
// correction operations fail with ErrCorrectionUnavailable.
func (s *Service) SetCorrectionStore(c icg.CorrectionStore) { s.corrections = c }

// EdgeRef is the compact account of one edge in a correction result.
type EdgeRef struct {
	ID           string `json:"id"`
	FromID       string `json:"from_id"`
	ToID         string `json:"to_id"`
	RelationType string `json:"relation_type"`
}

// RemovalResult says what one entity removal took with it.
type RemovalResult struct {
	EntityID         string    `json:"entity_id"`
	EdgesRemoved     []EdgeRef `json:"edges_removed"`
	ChildrenDetached []string  `json:"children_detached"`
}

// RetypeResult says what a type change moved. The entity gets a new id, since
// the id carries the type; its edges keep their ids and are re-pointed.
type RetypeResult struct {
	OldID         string    `json:"old_id"`
	NewID         string    `json:"new_id"`
	TypeID        string    `json:"type_id"`
	EdgesMoved    []EdgeRef `json:"edges_moved"`
	ChildrenMoved []string  `json:"children_moved"`
}

// correctionGuard fails closed without a workspace, a reason, the correction store or
// an audit trail; it returns the cleaned reason.
func (s *Service) correctionGuard(workspaceID, reason string) (string, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return "", err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", icg.ErrReasonRequired
	}
	if len(reason) > maxReasonLength {
		return "", fmt.Errorf("%w: longer than %d characters", icg.ErrReasonRequired, maxReasonLength)
	}
	if err := s.CorrectionsReady(); err != nil {
		return "", err
	}
	return reason, nil
}

// CorrectionsReady says whether the graph corrections can run (store and audit trail wired).
// A caller that writes elsewhere first, like the retire of a manifest, checks it before its first write.
func (s *Service) CorrectionsReady() error {
	if s.corrections == nil {
		return fmt.Errorf("%w: correction store not configured", icg.ErrCorrectionUnavailable)
	}
	if s.events == nil {
		return fmt.Errorf("%w: audit trail not configured, refusing a change that could not be recorded", icg.ErrCorrectionUnavailable)
	}
	return nil
}

// RemoveEntity removes an entity; without cascade it refuses while edges or children
// remain. Each removed edge and each detached child gets its own audit event.
func (s *Service) RemoveEntity(ctx context.Context, workspaceID, id, reason string, cascade bool) (RemovalResult, error) {
	reason, err := s.correctionGuard(workspaceID, reason)
	if err != nil {
		return RemovalResult{}, err
	}
	report, err := s.corrections.RemoveEntity(ctx, workspaceID, id, cascade)
	if err != nil {
		return RemovalResult{}, err
	}
	for _, e := range report.Edges {
		s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EdgeID: e.ID, Op: icg.EventDeleted,
			Before: edgeJSON(e), Reason: fmt.Sprintf("removed with entity %s: %s", id, reason)})
	}
	for _, child := range report.Children {
		s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EntityID: child, Op: icg.EventUpdated,
			Before: parentLinkJSON(child, id), After: parentLinkJSON(child, ""),
			Reason: fmt.Sprintf("parent %s removed: %s", id, reason)})
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EntityID: id, Op: icg.EventDeleted,
		Before: entityJSON(report.Entity), Reason: reason})
	return RemovalResult{EntityID: id, EdgesRemoved: edgeRefs(report.Edges), ChildrenDetached: nonNil(report.Children)}, nil
}

// UnlinkEdge removes exactly one edge and returns it as it was. The edge's
// history stays readable through the edge id.
func (s *Service) UnlinkEdge(ctx context.Context, workspaceID, edgeID, reason string) (EdgeRef, error) {
	reason, err := s.correctionGuard(workspaceID, reason)
	if err != nil {
		return EdgeRef{}, err
	}
	edge, err := s.corrections.DeleteEdge(ctx, workspaceID, edgeID)
	if err != nil {
		return EdgeRef{}, err
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EdgeID: edge.ID, Op: icg.EventDeleted,
		Before: edgeJSON(edge), Reason: reason})
	return edgeRef(edge), nil
}

// RetypeEntity changes a type by replacement: a new id, edges and children moved in one
// transaction. newID may be empty only for ids shaped env:type:name.
func (s *Service) RetypeEntity(ctx context.Context, workspaceID, id, newType, newID, reason string) (RetypeResult, error) {
	reason, err := s.correctionGuard(workspaceID, reason)
	if err != nil {
		return RetypeResult{}, err
	}
	newType = strings.TrimSpace(newType)
	if newType == "" {
		return RetypeResult{}, fmt.Errorf("%w: type_id is required", icg.ErrInvalidTypeID)
	}
	existing, err := s.store.GetEntity(ctx, workspaceID, id)
	if err != nil {
		return RetypeResult{}, err
	}
	if existing.TypeID == newType {
		return RetypeResult{}, fmt.Errorf("%w: entity %q is already of type %q", icg.ErrInvalidTypeID, id, newType)
	}
	if _, err := s.store.GetEntityType(ctx, newType); err != nil {
		if errors.Is(err, icg.ErrTypeNotFound) {
			return RetypeResult{}, fmt.Errorf("%w: %q is not a registered type", icg.ErrInvalidTypeID, newType)
		}
		return RetypeResult{}, err
	}
	next, err := retypedEntity(existing, newType, newID)
	if err != nil {
		return RetypeResult{}, err
	}
	if err := s.checkRetypedEdges(ctx, workspaceID, existing, newType); err != nil {
		return RetypeResult{}, err
	}
	report, err := s.corrections.ReplaceEntity(ctx, workspaceID, id, next)
	if err != nil {
		return RetypeResult{}, err
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EntityID: report.New.ID, Op: icg.EventCreated,
		After: entityJSON(report.New), Reason: fmt.Sprintf("retyped from %s (%s): %s", report.Old.TypeID, report.Old.ID, reason)})
	moved := make([]icg.Edge, 0, len(report.Edges))
	for _, m := range report.Edges {
		moved = append(moved, m.After)
		s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EdgeID: m.After.ID, Op: icg.EventUpdated,
			Before: edgeJSON(m.Before), After: edgeJSON(m.After),
			Reason: fmt.Sprintf("entity %s retyped to %s: %s", report.Old.ID, report.New.ID, reason)})
	}
	for _, child := range report.Children {
		s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EntityID: child, Op: icg.EventUpdated,
			Before: parentLinkJSON(child, report.Old.ID), After: parentLinkJSON(child, report.New.ID),
			Reason: fmt.Sprintf("parent %s retyped to %s: %s", report.Old.ID, report.New.ID, reason)})
	}
	s.emitEvent(ctx, icg.EntityEvent{WorkspaceID: workspaceID, EntityID: report.Old.ID, Op: icg.EventDeleted,
		Before: entityJSON(report.Old), Reason: fmt.Sprintf("retyped to %s as %s: %s", report.New.TypeID, report.New.ID, reason)})
	return RetypeResult{OldID: report.Old.ID, NewID: report.New.ID, TypeID: report.New.TypeID,
		EdgesMoved: edgeRefs(moved), ChildrenMoved: nonNil(report.Children)}, nil
}

// retypedEntity builds the replacement entity. Its id carries the new type, so
// the validity rule (an id's type segment must match its type) holds for it.
func retypedEntity(existing icg.Entity, newType, explicitID string) (icg.Entity, error) {
	newID := strings.TrimSpace(explicitID)
	switch {
	case newID != "":
		if newID == existing.ID {
			return icg.Entity{}, fmt.Errorf("%w: new_id must differ from the current id", icg.ErrDuplicateEntity)
		}
		if seg, ok := icg.IDTypeSegment(newID); ok && seg != newType {
			return icg.Entity{}, fmt.Errorf("%w: new_id %q carries type %q but the new type is %q", icg.ErrInvalidTypeID, newID, seg, newType)
		}
	default:
		seg, ok := icg.IDTypeSegment(existing.ID)
		if !ok || seg != existing.TypeID {
			return icg.Entity{}, fmt.Errorf("%w: id %q is not shaped env:type:name for its type, so pass new_id", icg.ErrInvalidTypeID, existing.ID)
		}
		newID, _ = icg.WithIDTypeSegment(existing.ID, newType)
	}
	next := existing
	next.ID = newID
	next.TypeID = newType
	next.ComplianceStatus = icg.StatusUnknown // the old evaluation described another type
	return next, nil
}

// checkRetypedEdges refuses a type change that would break an edge's relation type,
// the same rule LinkEdge applies.
func (s *Service) checkRetypedEdges(ctx context.Context, workspaceID string, existing icg.Entity, newType string) error {
	from, err := s.store.ListEdgesFrom(ctx, workspaceID, existing.ID)
	if err != nil {
		return err
	}
	to, err := s.store.ListEdgesTo(ctx, workspaceID, existing.ID)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var broken []string
	for _, e := range append(from, to...) {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		rt, err := s.store.GetRelationType(ctx, e.RelationType)
		if err != nil {
			if errors.Is(err, icg.ErrRelationTypeNotFound) {
				continue // a relation type that no longer exists constrains nothing
			}
			return err
		}
		fromType, err := s.endpointType(ctx, workspaceID, e.FromID, existing.ID, newType)
		if err != nil {
			return err
		}
		toType, err := s.endpointType(ctx, workspaceID, e.ToID, existing.ID, newType)
		if err != nil {
			return err
		}
		if (len(rt.FromTypes) > 0 && !contains(rt.FromTypes, fromType)) || (len(rt.ToTypes) > 0 && !contains(rt.ToTypes, toType)) {
			broken = append(broken, e.ID)
		}
	}
	if len(broken) > 0 {
		return fmt.Errorf("%w: type %q would break edge(s) %s", icg.ErrIncompatibleRelation, newType, strings.Join(broken, ", "))
	}
	return nil
}

func (s *Service) endpointType(ctx context.Context, workspaceID, endpointID, retypedID, newType string) (string, error) {
	if endpointID == retypedID {
		return newType, nil
	}
	ent, err := s.store.GetEntity(ctx, workspaceID, endpointID)
	if err != nil {
		return "", fmt.Errorf("edge endpoint %q: %w", endpointID, err)
	}
	return ent.TypeID, nil
}

func edgeRef(e icg.Edge) EdgeRef {
	return EdgeRef{ID: e.ID, FromID: e.FromID, ToID: e.ToID, RelationType: e.RelationType}
}

func edgeRefs(edges []icg.Edge) []EdgeRef {
	out := make([]EdgeRef, 0, len(edges))
	for _, e := range edges {
		out = append(out, edgeRef(e))
	}
	return out
}

func nonNil(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

// parentLinkJSON is the audit snapshot of a child's parent link.
func parentLinkJSON(id, parentID string) json.RawMessage {
	b, err := json.Marshal(map[string]string{"id": id, "parent_id": parentID})
	if err != nil {
		return nil
	}
	return b
}
