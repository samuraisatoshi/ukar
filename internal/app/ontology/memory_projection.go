package ontology

import (
	"context"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

// MemoryProjector projects workspace_kb, tip, sessionqa, reflexion, and memory
// records into the domain ontology graph using strictly TBox-valid classes and edges.
type MemoryProjector struct {
	svc *Service
}

// NewMemoryProjector creates a MemoryProjector over svc.
func NewMemoryProjector(svc *Service) *MemoryProjector {
	if svc == nil {
		return nil
	}
	return &MemoryProjector{svc: svc}
}

// ProjectKBEntry upserts a Problem and Decision for a KB entry and links them with resolves.
// If targetID is non-empty, it also attempts an addresses edge from the Decision to targetID.
func (p *MemoryProjector) ProjectKBEntry(ctx context.Context, ws, id, problem, solution, targetID string) error {
	if p == nil || p.svc == nil || strings.TrimSpace(ws) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	probID := "PROB-KB-" + strings.TrimSpace(id)
	decID := "DEC-KB-" + strings.TrimSpace(id)
	if _, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          probID,
		WorkspaceID: ws,
		Kind:        domain.NodeProblem,
		Title:       firstLine(problem, id),
		Description: problem,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "workspace_kb", "source_id": id},
	}); err != nil {
		return err
	}
	if _, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          decID,
		WorkspaceID: ws,
		Kind:        domain.NodeDecision,
		Title:       firstLine(solution, id),
		Description: solution,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "workspace_kb", "source_id": id},
	}); err != nil {
		return err
	}
	if _, err := p.svc.LinkEdge(ctx, LinkEdgeInput{
		ID:          "proj:" + decID + "->resolves->" + probID,
		WorkspaceID: ws,
		FromKind:    domain.EndpointOntology,
		FromID:      decID,
		ToKind:      domain.EndpointOntology,
		ToID:        probID,
		Kind:        domain.RelResolves,
		Status:      domain.StatusImplemented,
		Provenance:  domain.ProvenanceExtractedSDD,
		Confidence:  1.0,
	}); err != nil {
		return err
	}
	if t := strings.TrimSpace(targetID); t != "" {
		_, _ = p.svc.LinkEdge(ctx, LinkEdgeInput{
			ID:          "proj:" + decID + "->addresses->" + t,
			WorkspaceID: ws,
			FromKind:    domain.EndpointOntology,
			FromID:      decID,
			ToKind:      domain.EndpointOntology,
			ToID:        t,
			Kind:        domain.RelAddresses,
			Status:      domain.StatusImplemented,
			Provenance:  domain.ProvenanceExtractedSDD,
			Confidence:  0.9,
		})
	}
	return nil
}

// ProjectTip upserts a Constraint node for a workspace tip.
func (p *MemoryProjector) ProjectTip(ctx context.Context, ws, id, content string) error {
	if p == nil || p.svc == nil || strings.TrimSpace(ws) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	nodeID := "CONST-TIP-" + strings.TrimSpace(id)
	_, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          nodeID,
		WorkspaceID: ws,
		Kind:        domain.NodeConstraint,
		Title:       firstLine(content, id),
		Description: content,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "tip", "source_id": id},
	})
	return err
}

// ProjectSessionQA upserts a Problem and Decision for a decided session Q&A item.
func (p *MemoryProjector) ProjectSessionQA(ctx context.Context, ws, id, question, decision string) error {
	if p == nil || p.svc == nil || strings.TrimSpace(ws) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	probID := "PROB-QA-" + strings.TrimSpace(id)
	decID := "DEC-QA-" + strings.TrimSpace(id)
	if _, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          probID,
		WorkspaceID: ws,
		Kind:        domain.NodeProblem,
		Title:       firstLine(question, id),
		Description: question,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "sessionqa", "source_id": id},
	}); err != nil {
		return err
	}
	if _, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          decID,
		WorkspaceID: ws,
		Kind:        domain.NodeDecision,
		Title:       firstLine(decision, id),
		Description: decision,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "sessionqa", "source_id": id},
	}); err != nil {
		return err
	}
	_, err := p.svc.LinkEdge(ctx, LinkEdgeInput{
		ID:          "proj:" + decID + "->resolves->" + probID,
		WorkspaceID: ws,
		FromKind:    domain.EndpointOntology,
		FromID:      decID,
		ToKind:      domain.EndpointOntology,
		ToID:        probID,
		Kind:        domain.RelResolves,
		Status:      domain.StatusImplemented,
		Provenance:  domain.ProvenanceAuthored,
		Confidence:  1.0,
	})
	return err
}

// ProjectReflexion upserts a Constraint node for a reflexion lesson.
func (p *MemoryProjector) ProjectReflexion(ctx context.Context, ws, id, lesson string) error {
	if p == nil || p.svc == nil || strings.TrimSpace(ws) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	_, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          "CONST-REFL-" + strings.TrimSpace(id),
		WorkspaceID: ws,
		Kind:        domain.NodeConstraint,
		Title:       firstLine(lesson, id),
		Description: lesson,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "reflexion", "source_id": id},
	})
	return err
}

// ProjectMemoryRecord upserts a Constraint node tagged as projection_source=memory_index.
func (p *MemoryProjector) ProjectMemoryRecord(ctx context.Context, ws, id, title, summary string) error {
	if p == nil || p.svc == nil || strings.TrimSpace(ws) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	_, err := p.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          "MEM-" + strings.TrimSpace(id),
		WorkspaceID: ws,
		Kind:        domain.NodeConstraint,
		Title:       firstLine(title, id),
		Description: summary,
		Status:      domain.StatusImplemented,
		Metadata:    map[string]string{"projection_source": "memory_index", "source_id": id},
	})
	return err
}

func firstLine(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > 120 {
		return s[:120]
	}
	return s
}
