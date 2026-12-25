package ontology

import (
	"context"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

// ProposedBinding is a single LLM-suggested ontology node/edge pair awaiting review.
type ProposedBinding struct {
	NodeID      string
	Kind        domain.NodeKind
	Title       string
	Description string
	SymbolFQN   string
	EvidenceRef string // must contain file:line evidence
}

// ProposalInference abstracts optional local LLM mining for unmapped modules.
type ProposalInference interface {
	ProposeForModule(ctx context.Context, workspaceID, moduleName string, symbols []string) ([]ProposedBinding, error)
}

// LLMProposalWorker mines unmapped modules and persists accepted proposals
// strictly inside quarantine (status=planned, metadata.quarantine=proposed).
type LLMProposalWorker struct {
	svc       *Service
	inference ProposalInference
}

// NewLLMProposalWorker creates a quarantine-enforcing LLMProposalWorker.
func NewLLMProposalWorker(svc *Service, inf ProposalInference) *LLMProposalWorker {
	return &LLMProposalWorker{svc: svc, inference: inf}
}

// HasInference reports whether a live inference backend is configured.
func (w *LLMProposalWorker) HasInference() bool {
	return w != nil && w.inference != nil
}

// ProposeModule stores only proposals carrying non-empty file:line EvidenceRef.
// Returns (accepted, rejected, error).
func (w *LLMProposalWorker) ProposeModule(ctx context.Context, workspaceID, moduleName string, symbols []string) (int, int, error) {
	if workspaceID == "" {
		return 0, 0, domain.ErrEmptyWorkspace
	}
	if w.inference == nil || w.svc == nil || len(symbols) == 0 {
		return 0, 0, nil
	}
	proposals, err := w.inference.ProposeForModule(ctx, workspaceID, moduleName, symbols)
	if err != nil {
		return 0, 0, err
	}
	accepted, rejected := 0, 0
	for _, p := range proposals {
		if !hasFileLineEvidence(p.EvidenceRef) || strings.TrimSpace(p.NodeID) == "" || strings.TrimSpace(p.Title) == "" {
			rejected++
			continue
		}
		_, uerr := w.svc.UpsertNode(ctx, UpsertNodeInput{
			ID:          p.NodeID,
			WorkspaceID: workspaceID,
			Kind:        p.Kind,
			Title:       p.Title,
			Description: p.Description,
			Status:      domain.StatusPlanned, // NEVER auto-verified
			Metadata: map[string]string{
				"quarantine":   "proposed",
				"evidence_ref": p.EvidenceRef,
				"module":       moduleName,
			},
		})
		if uerr != nil {
			rejected++
			continue
		}
		if strings.TrimSpace(p.SymbolFQN) != "" {
			relKind := domain.RelEnforcedBy
			if p.Kind == domain.NodeCapability || p.Kind == domain.NodeObjective {
				relKind = domain.RelRealizedBy
			}
			_, _ = w.svc.LinkEdge(ctx, LinkEdgeInput{
				ID:          "prop:" + p.NodeID + "->" + p.SymbolFQN,
				WorkspaceID: workspaceID,
				FromKind:    domain.EndpointOntology,
				FromID:      p.NodeID,
				ToKind:      domain.EndpointCodeEntity,
				ToID:        p.SymbolFQN,
				Kind:        relKind,
				Status:      domain.StatusPlanned,
				Provenance:  domain.ProvenanceInferredLLM,
				Confidence:  0.6,
				EvidenceRef: p.EvidenceRef,
				Metadata:    map[string]string{"quarantine": "proposed"},
			})
		}
		accepted++
	}
	return accepted, rejected, nil
}

func hasFileLineEvidence(ref string) bool {
	ref = strings.TrimSpace(ref)
	idx := strings.LastIndex(ref, ":")
	if idx <= 0 || idx >= len(ref)-1 {
		return false
	}
	for _, r := range ref[idx+1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// GetModuleMinedHash reads the last mined content hash from mod:<moduleName> metadata.
func (w *LLMProposalWorker) GetModuleMinedHash(ctx context.Context, workspaceID, moduleName string) string {
	if w == nil || w.svc == nil || strings.TrimSpace(moduleName) == "" {
		return ""
	}
	node, err := w.svc.GetNode(ctx, workspaceID, "mod:"+moduleName)
	if err != nil || node.Metadata == nil {
		return ""
	}
	return strings.TrimSpace(node.Metadata["mined_hash"])
}

// RecordModuleMinedHash stores the mined content hash on mod:<moduleName> metadata.
func (w *LLMProposalWorker) RecordModuleMinedHash(ctx context.Context, workspaceID, moduleName, hash string) {
	if w == nil || w.svc == nil || strings.TrimSpace(moduleName) == "" || strings.TrimSpace(hash) == "" {
		return
	}
	nodeID := "mod:" + moduleName
	existing, err := w.svc.GetNode(ctx, workspaceID, nodeID)
	meta := make(map[string]string)
	kind := domain.NodeCapability
	title := moduleName
	desc := "Ontology mining content-hash stamp for module " + moduleName
	status := domain.StatusImplemented
	if err == nil {
		kind = existing.Kind
		title = existing.Title
		desc = existing.Description
		status = existing.Status
		for k, v := range existing.Metadata {
			meta[k] = v
		}
	}
	meta["mined_hash"] = strings.TrimSpace(hash)
	meta["source"] = "module_mine_stamp"
	_, _ = w.svc.UpsertNode(ctx, UpsertNodeInput{
		ID:          nodeID,
		WorkspaceID: workspaceID,
		Kind:        kind,
		Title:       title,
		Description: desc,
		Status:      status,
		Metadata:    meta,
	})
}
