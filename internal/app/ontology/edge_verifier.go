package ontology

import (
	"context"
	"errors"
	"slices"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const maxVerifyFindings = 50

// CodeEntityEvidence holds deterministic DomainMap evidence for one code symbol.
type CodeEntityEvidence struct {
	FQN         string
	ContentHash string
	File        string
	Line        int
	Roles       []string
}

// EdgeEvidenceProvider supplies batched code-entity and workspace-file evidence.
type EdgeEvidenceProvider interface {
	LookupCodeEntities(ctx context.Context, workspaceID string, fqns []string) (map[string]CodeEntityEvidence, error)
	HashWorkspaceFile(ctx context.Context, workspaceID, relPath string) (hash string, exists bool, err error)
}

// VerifyEdgesInput scopes a deterministic edge verification pass.
type VerifyEdgesInput struct {
	WorkspaceID        string
	DryRun             bool
	IncludeImplemented bool
	NodeID             string
}

// EdgeVerifyFinding records one edge outcome during verification.
type EdgeVerifyFinding struct {
	EdgeID     string `json:"edge_id"`
	FromID     string `json:"from_id"`
	ToID       string `json:"to_id"`
	Kind       string `json:"kind"`
	PrevStatus string `json:"prev_status"`
	NextStatus string `json:"next_status"`
	Reason     string `json:"reason"`
}

// VerifyEdgesReport summarizes deterministic ontology edge verification.
type VerifyEdgesReport struct {
	WorkspaceID        string              `json:"workspace_id"`
	DryRun             bool                `json:"dry_run"`
	Checked            int                 `json:"checked"`
	PromotedToVerified int                 `json:"promoted_to_verified"`
	AlreadyVerified    int                 `json:"already_verified"`
	Deprecated         int                 `json:"deprecated"`
	Drifted            int                 `json:"drifted"`
	SkippedQuarantined int                 `json:"skipped_quarantined"`
	MissingTargets     int                 `json:"missing_targets"`
	RoleMismatches     int                 `json:"role_mismatches"`
	Findings           []EdgeVerifyFinding `json:"findings,omitempty"`
}

// EdgeVerificationService promotes proposed/implemented edges to verified using
// deterministic DomainMap and workspace-file SHA-256 evidence.
type EdgeVerificationService struct {
	svc      *Service
	provider EdgeEvidenceProvider
}

// NewEdgeVerificationService constructs an EdgeVerificationService.
func NewEdgeVerificationService(svc *Service, provider EdgeEvidenceProvider) *EdgeVerificationService {
	return &EdgeVerificationService{svc: svc, provider: provider}
}

// Verify evaluates eligible edges inside workspaceID against live evidence.
func (s *EdgeVerificationService) Verify(ctx context.Context, in VerifyEdgesInput) (VerifyEdgesReport, error) {
	ws := strings.TrimSpace(in.WorkspaceID)
	if ws == "" {
		return VerifyEdgesReport{}, domain.ErrEmptyWorkspace
	}
	if s.provider == nil {
		return VerifyEdgesReport{}, errors.New("ontology: edge evidence provider not configured")
	}
	filter := domain.EdgeFilter{Limit: 10000}
	if nid := strings.TrimSpace(in.NodeID); nid != "" {
		filter.FromKind = domain.EndpointOntology
		filter.FromID = nid
	}
	edges, err := s.svc.ListEdges(ctx, ws, filter)
	if err != nil {
		return VerifyEdgesReport{}, err
	}
	rep := VerifyEdgesReport{WorkspaceID: ws, DryRun: in.DryRun}

	eligible := make([]domain.OntologyEdge, 0, len(edges))
	fqnSet := map[string]struct{}{}
	for _, e := range edges {
		if !isEligibleEdge(e, in.IncludeImplemented) {
			continue
		}
		eligible = append(eligible, e)
		if e.ToKind == domain.EndpointCodeEntity && isCodeEdgeKind(e.Kind) {
			fqnSet[e.ToID] = struct{}{}
		}
	}
	fqns := make([]string, 0, len(fqnSet))
	for f := range fqnSet {
		fqns = append(fqns, f)
	}
	codeMap := map[string]CodeEntityEvidence{}
	if len(fqns) > 0 {
		codeMap, err = s.provider.LookupCodeEntities(ctx, ws, fqns)
		if err != nil {
			return VerifyEdgesReport{}, err
		}
	}
	nodeCache := map[string]domain.OntologyNode{}
	nodeMissing := map[string]bool{}
	for _, e := range eligible {
		rep.Checked++
		if e.FromKind == domain.EndpointOntology {
			src, ok := loadCachedNode(ctx, s.svc, ws, e.FromID, nodeCache, nodeMissing)
			if !ok {
				rep.SkippedQuarantined++
				appendFinding(&rep, e, string(e.Status), "missing_source_node")
				continue
			}
			if src.Status == domain.StatusDeprecated {
				if s.applyEdge(ctx, &rep, in.DryRun, e, domain.StatusDeprecated, e.TargetHash, "source_node_deprecated") {
					rep.Deprecated++
				}
				continue
			}
			if src.Status == domain.StatusProposed {
				rep.SkippedQuarantined++
				appendFinding(&rep, e, string(e.Status), "source_node_quarantined")
				continue
			}
		}
		switch {
		case e.ToKind == domain.EndpointCodeEntity && isCodeEdgeKind(e.Kind):
			s.verifyCodeEdge(ctx, &rep, in.DryRun, e, codeMap)
		case (e.ToKind == domain.EndpointTLASpec || e.ToKind == domain.EndpointVaultDoc) && e.Kind == domain.RelVerifiedBy:
			s.verifyFileEdge(ctx, &rep, in.DryRun, ws, e)
		}
	}
	return rep, nil
}

func (s *EdgeVerificationService) verifyCodeEdge(
	ctx context.Context, rep *VerifyEdgesReport, dryRun bool, e domain.OntologyEdge, codeMap map[string]CodeEntityEvidence,
) {
	ev, ok := codeMap[e.ToID]
	if !ok || strings.TrimSpace(ev.ContentHash) == "" {
		rep.MissingTargets++
		s.handleInvalidTarget(ctx, rep, dryRun, e, "missing_code_entity")
		return
	}
	if e.Kind == domain.RelEnforcedBy && strings.HasPrefix(e.FromID, "CONST-SEC-") {
		wantRole := strings.ToLower(strings.TrimPrefix(e.FromID, "CONST-SEC-"))
		if !hasRoleFold(ev.Roles, wantRole) {
			rep.RoleMismatches++
			s.handleInvalidTarget(ctx, rep, dryRun, e, "security_role_mismatch:"+wantRole)
			return
		}
	}
	s.verifyHashMatch(ctx, rep, dryRun, e, strings.TrimSpace(ev.ContentHash), "code_entity_verified")
}

func (s *EdgeVerificationService) verifyFileEdge(
	ctx context.Context, rep *VerifyEdgesReport, dryRun bool, ws string, e domain.OntologyEdge,
) {
	hash, exists, err := s.provider.HashWorkspaceFile(ctx, ws, e.ToID)
	if err != nil {
		appendFinding(rep, e, string(e.Status), "file_hash_error:"+err.Error())
		return
	}
	if !exists || strings.TrimSpace(hash) == "" {
		rep.MissingTargets++
		s.handleInvalidTarget(ctx, rep, dryRun, e, "missing_workspace_file")
		return
	}
	s.verifyHashMatch(ctx, rep, dryRun, e, strings.TrimSpace(hash), "workspace_file_verified")
}

func (s *EdgeVerificationService) verifyHashMatch(
	ctx context.Context, rep *VerifyEdgesReport, dryRun bool, e domain.OntologyEdge, liveHash, okReason string,
) {
	if (e.Status == domain.StatusVerified || e.Status == domain.StatusImplemented) && e.TargetHash != "" {
		if e.TargetHash != liveHash {
			if s.applyEdge(ctx, rep, dryRun, e, domain.StatusDrifted, e.TargetHash, "target_hash_changed") {
				rep.Drifted++
			}
			return
		}
		if e.Status == domain.StatusVerified {
			rep.AlreadyVerified++
			return
		}
	}
	if s.applyEdge(ctx, rep, dryRun, e, domain.StatusVerified, liveHash, okReason) {
		rep.PromotedToVerified++
	}
}

func (s *EdgeVerificationService) handleInvalidTarget(
	ctx context.Context, rep *VerifyEdgesReport, dryRun bool, e domain.OntologyEdge, reason string,
) {
	if e.Status == domain.StatusProposed {
		if s.applyEdge(ctx, rep, dryRun, e, domain.StatusDeprecated, e.TargetHash, reason) {
			rep.Deprecated++
		}
		return
	}
	if s.applyEdge(ctx, rep, dryRun, e, domain.StatusDrifted, e.TargetHash, reason) {
		rep.Drifted++
	}
}

func (s *EdgeVerificationService) applyEdge(
	ctx context.Context, rep *VerifyEdgesReport, dryRun bool, e domain.OntologyEdge,
	nextStatus domain.LifecycleStatus, nextHash, reason string,
) bool {
	if dryRun || (e.Status == nextStatus && e.TargetHash == nextHash) {
		appendFinding(rep, e, string(nextStatus), reason)
		return true
	}
	if err := s.svc.UpdateEdgeStatus(ctx, rep.WorkspaceID, e.ID, nextStatus, nextHash); err != nil {
		appendFinding(rep, e, string(e.Status), "update_error:"+err.Error())
		return false
	}
	if s.svc.onMutation != nil && e.FromID != "" {
		s.svc.onMutation(rep.WorkspaceID, e.FromID)
	}
	appendFinding(rep, e, string(nextStatus), reason)
	return true
}

func isEligibleEdge(e domain.OntologyEdge, includeImplemented bool) bool {
	if e.Status == domain.StatusProposed || e.Status == domain.StatusVerified {
		return true
	}
	return includeImplemented && e.Status == domain.StatusImplemented
}

func isCodeEdgeKind(k domain.RelationKind) bool {
	return k == domain.RelRealizedBy || k == domain.RelEnforcedBy || k == domain.RelVerifiedBy
}

func hasRoleFold(roles []string, want string) bool {
	return slices.ContainsFunc(roles, func(r string) bool {
		return strings.EqualFold(strings.TrimSpace(r), want)
	})
}

func loadCachedNode(
	ctx context.Context, svc *Service, ws, id string,
	cache map[string]domain.OntologyNode, missing map[string]bool,
) (domain.OntologyNode, bool) {
	if missing[id] {
		return domain.OntologyNode{}, false
	}
	if n, ok := cache[id]; ok {
		return n, true
	}
	n, err := svc.GetNode(ctx, ws, id)
	if err != nil {
		missing[id] = true
		return domain.OntologyNode{}, false
	}
	cache[id] = n
	return n, true
}

func appendFinding(rep *VerifyEdgesReport, e domain.OntologyEdge, nextStatus, reason string) {
	if len(rep.Findings) >= maxVerifyFindings {
		return
	}
	rep.Findings = append(rep.Findings, EdgeVerifyFinding{
		EdgeID:     e.ID,
		FromID:     e.FromID,
		ToID:       e.ToID,
		Kind:       string(e.Kind),
		PrevStatus: string(e.Status),
		NextStatus: nextStatus,
		Reason:     reason,
	})
}
