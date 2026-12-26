package ontology

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const (
	maxBootstrapModules      = 40
	maxEntitiesPerModule     = 5
	maxRoleBindingsPerRole   = 15
	defaultModuleConfidence  = 0.85
	defaultRoleConfidence    = 0.90
	defaultHierarchyConf     = 1.0
	quarantineStateProposed  = "proposed"
)

// BootstrapItem is a normalized artifact mined deterministically from a brownfield repo.
type BootstrapItem struct {
	ID          string
	Title       string
	Description string
	Status      domain.LifecycleStatus
	Metadata    map[string]string
}

// DomainMapModule groups analyzed DomainMap entities into one candidate capability module.
type DomainMapModule struct {
	ModuleKey     string
	Label         string
	TopEntityFQNs []string
	EntityCount   int
}

// DomainMapRoleBinding captures a critical security-role entity from dm_entity_roles.
type DomainMapRoleBinding struct {
	Role      string
	RuleID    string
	EntityFQN string
	File      string
	Line      int
}

// EpicCardLink connects a kanban epic to one child card.
type EpicCardLink struct {
	EpicID string
	CardID string
}

// BootstrapSource supplies existing epics, cards, KB entries, vault ADRs, and formal specs.
type BootstrapSource interface {
	ListEpics(ctx context.Context, workspaceID string) ([]BootstrapItem, error)
	ListCards(ctx context.Context, workspaceID string) ([]BootstrapItem, error)
	ListKBEntries(ctx context.Context, workspaceID string) ([]BootstrapItem, error)
	ListVaultADRs(ctx context.Context, workspaceID string) ([]BootstrapItem, error)
	ListFormalSpecs(ctx context.Context, workspaceID string) ([]BootstrapItem, error)
}

// DomainMapBootstrapSource supplies code-derived modules, critical role bindings, and epic-card links.
type DomainMapBootstrapSource interface {
	ListDomainMapModules(ctx context.Context, workspaceID string) ([]DomainMapModule, error)
	ListSecurityRoleBindings(ctx context.Context, workspaceID string) ([]DomainMapRoleBinding, error)
	ListEpicCardLinks(ctx context.Context, workspaceID string) ([]EpicCardLink, error)
}

// BootstrapReport summarizes how many ontology nodes and edges were upserted from each source.
type BootstrapReport struct {
	WorkspaceID         string `json:"workspace_id"`
	Epics               int    `json:"epics"`
	Cards               int    `json:"cards"`
	KBEntries           int    `json:"kb_entries"`
	VaultADRs           int    `json:"vault_adrs"`
	FormalSpecs         int    `json:"formal_specs"`
	DomainModules       int    `json:"domain_modules"`
	SecurityConstraints int    `json:"security_constraints"`
	EdgesLinked         int    `json:"edges_linked"`
	Quarantined         int    `json:"quarantined"`
	Total               int    `json:"total"`
}

// DeterministicBootstrapper mines existing repository artifacts idempotently into onto_nodes and onto_edges.
type DeterministicBootstrapper struct {
	svc      *Service
	source   BootstrapSource
	dmSource DomainMapBootstrapSource
}

// NewDeterministicBootstrapper creates a brownfield bootstrapper.
func NewDeterministicBootstrapper(svc *Service, source BootstrapSource) *DeterministicBootstrapper {
	return &DeterministicBootstrapper{svc: svc, source: source}
}

// WithDomainMapSource attaches optional DomainMap and Kanban hierarchy mining.
func (b *DeterministicBootstrapper) WithDomainMapSource(src DomainMapBootstrapSource) *DeterministicBootstrapper {
	b.dmSource = src
	return b
}

// Run executes all deterministic brownfield miners inside workspaceID.
func (b *DeterministicBootstrapper) Run(ctx context.Context, workspaceID string) (BootstrapReport, error) {
	if workspaceID == "" {
		return BootstrapReport{}, domain.ErrEmptyWorkspace
	}
	rep := BootstrapReport{WorkspaceID: workspaceID}
	if b.source == nil || b.svc == nil {
		return rep, nil
	}

	mine := func(items []BootstrapItem, prefix string, kind domain.NodeKind, prov string, edgeKind domain.RelationKind, toKind domain.EndpointKind, edgeProv domain.Provenance) int {
		count := 0
		for _, it := range items {
			if it.ID == "" || it.Title == "" {
				continue
			}
			st := it.Status
			if !st.Valid() {
				st = domain.StatusImplemented
			}
			meta := map[string]string{"source": prov, "bootstrapped": "true"}
			for k, v := range it.Metadata {
				meta[k] = v
			}
			nodeID := prefix + it.ID
			nodeStatus, mergedMeta, owner, _, nerr := b.preserveCuratedNode(ctx, workspaceID, nodeID, st, meta)
			if nerr != nil {
				continue
			}
			if _, err := b.svc.UpsertNode(ctx, UpsertNodeInput{
				ID:          nodeID,
				WorkspaceID: workspaceID,
				Kind:        kind,
				Title:       it.Title,
				Description: it.Description,
				Status:      nodeStatus,
				Owner:       owner,
				Metadata:    mergedMeta,
			}); err != nil {
				continue
			}
			count++
			if fileRef := strings.TrimSpace(meta["file"]); fileRef != "" && edgeKind != "" {
				edgeID := "boot:" + nodeID + "->" + string(edgeKind) + "->" + fileRef
				edgeID, edgeStatus, targetHash, edgeProv, edgeMeta, eerr := b.preserveCuratedEdge(
					ctx, workspaceID, edgeID, domain.EndpointOntology, nodeID, toKind, fileRef, edgeKind,
					nodeStatus, st, edgeProv, nil,
				)
				if eerr != nil {
					continue
				}
				if _, err := b.svc.LinkEdge(ctx, LinkEdgeInput{
					ID:          edgeID,
					WorkspaceID: workspaceID,
					FromKind:    domain.EndpointOntology,
					FromID:      nodeID,
					ToKind:      toKind,
					ToID:        fileRef,
					Kind:        edgeKind,
					Status:      edgeStatus,
					Provenance:  edgeProv,
					Confidence:  1.0,
					EvidenceRef: fileRef,
					TargetHash:  targetHash,
					Metadata:    edgeMeta,
				}); err == nil {
					rep.EdgesLinked++
				}
			}
		}
		return count
	}

	if items, err := b.source.ListEpics(ctx, workspaceID); err == nil {
		rep.Epics = mine(items, "CAP-EP-", domain.NodeCapability, "epic", "", "", "")
	}
	if items, err := b.source.ListCards(ctx, workspaceID); err == nil {
		rep.Cards = mine(items, "BR-CD-", domain.NodeBusinessRule, "card", "", "", "")
	}
	if items, err := b.source.ListKBEntries(ctx, workspaceID); err == nil {
		rep.KBEntries = mine(items, "PRB-KB-", domain.NodeProblem, "kb", "", "", "")
	}
	if items, err := b.source.ListVaultADRs(ctx, workspaceID); err == nil {
		rep.VaultADRs = mine(items, "DEC-ADR-", domain.NodeDecision, "vault_adr", domain.RelVerifiedBy, domain.EndpointVaultDoc, domain.ProvenanceExtractedSDD)
	}
	if items, err := b.source.ListFormalSpecs(ctx, workspaceID); err == nil {
		rep.FormalSpecs = mine(items, "INV-SPEC-", domain.NodeInvariant, "formal_spec", domain.RelVerifiedBy, domain.EndpointTLASpec, domain.ProvenanceVerifiedTLA)
	}

	if b.dmSource != nil {
		b.mineDomainMapModules(ctx, workspaceID, &rep)
		b.mineSecurityRoles(ctx, workspaceID, &rep)
		b.mineEpicCardLinks(ctx, workspaceID, &rep)
	}

	rep.Total = rep.Epics + rep.Cards + rep.KBEntries + rep.VaultADRs + rep.FormalSpecs + rep.DomainModules + rep.SecurityConstraints
	return rep, nil
}

func (b *DeterministicBootstrapper) mineDomainMapModules(ctx context.Context, ws string, rep *BootstrapReport) {
	mods, err := b.dmSource.ListDomainMapModules(ctx, ws)
	if err != nil {
		return
	}
	if len(mods) > maxBootstrapModules {
		mods = mods[:maxBootstrapModules]
	}
	for _, m := range mods {
		key := strings.TrimSpace(m.ModuleKey)
		if key == "" {
			continue
		}
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = key
		}
		nodeID := "CAP-MOD-" + slugID(key)
		desc := fmt.Sprintf("DomainMap module %s (%d analyzed entities).", key, m.EntityCount)
		nodeMeta := map[string]string{
			"source":       "domainmap_module",
			"bootstrapped": "true",
			"quarantine":   quarantineStateProposed,
			"module":       key,
			"entity_count": fmt.Sprintf("%d", m.EntityCount),
		}
		nodeStatus, mergedMeta, owner, newlyQuarantined, nerr := b.preserveCuratedNode(ctx, ws, nodeID, domain.StatusProposed, nodeMeta)
		if nerr != nil {
			continue
		}
		if _, err := b.svc.UpsertNode(ctx, UpsertNodeInput{
			ID:          nodeID,
			WorkspaceID: ws,
			Kind:        domain.NodeCapability,
			Title:       "Module: " + label,
			Description: desc,
			Status:      nodeStatus,
			Criticality: domain.CriticalityMedium,
			Owner:       owner,
			Metadata:    mergedMeta,
		}); err != nil {
			continue
		}
		rep.DomainModules++
		if newlyQuarantined {
			rep.Quarantined++
		}

		limit := min(len(m.TopEntityFQNs), maxEntitiesPerModule)
		for _, fqn := range m.TopEntityFQNs[:limit] {
			fqn = strings.TrimSpace(fqn)
			if fqn == "" {
				continue
			}
			edgeID := "boot:" + nodeID + "->realized_by->" + fqn
			edgeID, edgeStatus, targetHash, edgeProv, edgeMeta, eerr := b.preserveCuratedEdge(
				ctx, ws, edgeID, domain.EndpointOntology, nodeID, domain.EndpointCodeEntity, fqn, domain.RelRealizedBy,
				nodeStatus, domain.StatusProposed, domain.ProvenanceExtractedAST,
				map[string]string{"quarantine": quarantineStateProposed},
			)
			if eerr != nil {
				continue
			}
			if _, err := b.svc.LinkEdge(ctx, LinkEdgeInput{
				ID:          edgeID,
				WorkspaceID: ws,
				FromKind:    domain.EndpointOntology,
				FromID:      nodeID,
				ToKind:      domain.EndpointCodeEntity,
				ToID:        fqn,
				Kind:        domain.RelRealizedBy,
				Status:      edgeStatus,
				Provenance:  edgeProv,
				Confidence:  defaultModuleConfidence,
				EvidenceRef: key,
				TargetHash:  targetHash,
				Metadata:    edgeMeta,
			}); err == nil {
				rep.EdgesLinked++
			}
		}
	}
}

func (b *DeterministicBootstrapper) mineSecurityRoles(ctx context.Context, ws string, rep *BootstrapReport) {
	bindings, err := b.dmSource.ListSecurityRoleBindings(ctx, ws)
	if err != nil {
		return
	}
	byRole := make(map[string][]DomainMapRoleBinding)
	for _, rb := range bindings {
		role := strings.TrimSpace(strings.ToLower(rb.Role))
		if role == "" || strings.TrimSpace(rb.EntityFQN) == "" {
			continue
		}
		byRole[role] = append(byRole[role], rb)
	}
	for _, role := range []string{"http_handler", "db_access", "secret_read"} {
		list := byRole[role]
		if len(list) == 0 {
			continue
		}
		nodeID := "CONST-SEC-" + strings.ToUpper(strings.ReplaceAll(role, "-", "_"))
		title := securityRoleTitle(role)
		desc := fmt.Sprintf("Critical %s surface detected by DomainMap (%d bindings).", role, len(list))
		nodeMeta := map[string]string{
			"source":       "domainmap_role",
			"bootstrapped": "true",
			"quarantine":   quarantineStateProposed,
			"role":         role,
		}
		nodeStatus, mergedMeta, owner, newlyQuarantined, nerr := b.preserveCuratedNode(ctx, ws, nodeID, domain.StatusProposed, nodeMeta)
		if nerr != nil {
			continue
		}
		if _, err := b.svc.UpsertNode(ctx, UpsertNodeInput{
			ID:          nodeID,
			WorkspaceID: ws,
			Kind:        domain.NodeConstraint,
			Title:       title,
			Description: desc,
			Status:      nodeStatus,
			Criticality: domain.CriticalityHigh,
			Owner:       owner,
			Metadata:    mergedMeta,
		}); err != nil {
			continue
		}
		rep.SecurityConstraints++
		if newlyQuarantined {
			rep.Quarantined++
		}

		limit := min(len(list), maxRoleBindingsPerRole)
		for _, rb := range list[:limit] {
			ev := rb.EntityFQN
			if rb.File != "" && rb.Line > 0 {
				ev = fmt.Sprintf("%s:%d", rb.File, rb.Line)
			}
			edgeID := "boot:" + nodeID + "->enforced_by->" + rb.EntityFQN
			edgeID, edgeStatus, targetHash, edgeProv, edgeMeta, eerr := b.preserveCuratedEdge(
				ctx, ws, edgeID, domain.EndpointOntology, nodeID, domain.EndpointCodeEntity, rb.EntityFQN, domain.RelEnforcedBy,
				nodeStatus, domain.StatusProposed, domain.ProvenanceExtractedAST,
				map[string]string{"quarantine": quarantineStateProposed, "rule_id": rb.RuleID},
			)
			if eerr != nil {
				continue
			}
			if _, err := b.svc.LinkEdge(ctx, LinkEdgeInput{
				ID:          edgeID,
				WorkspaceID: ws,
				FromKind:    domain.EndpointOntology,
				FromID:      nodeID,
				ToKind:      domain.EndpointCodeEntity,
				ToID:        rb.EntityFQN,
				Kind:        domain.RelEnforcedBy,
				Status:      edgeStatus,
				Provenance:  edgeProv,
				Confidence:  defaultRoleConfidence,
				EvidenceRef: ev,
				TargetHash:  targetHash,
				Metadata:    edgeMeta,
			}); err == nil {
				rep.EdgesLinked++
			}
		}
	}
}

func (b *DeterministicBootstrapper) mineEpicCardLinks(ctx context.Context, ws string, rep *BootstrapReport) {
	links, err := b.dmSource.ListEpicCardLinks(ctx, ws)
	if err != nil {
		return
	}
	for _, l := range links {
		if strings.TrimSpace(l.EpicID) == "" || strings.TrimSpace(l.CardID) == "" {
			continue
		}
		fromID := "CAP-EP-" + strings.TrimSpace(l.EpicID)
		toID := "BR-CD-" + strings.TrimSpace(l.CardID)
		edgeID := "boot:" + fromID + "->decomposes_into->" + toID
		edgeID, edgeStatus, targetHash, edgeProv, edgeMeta, eerr := b.preserveCuratedEdge(
			ctx, ws, edgeID, domain.EndpointOntology, fromID, domain.EndpointOntology, toID, domain.RelDecomposesInto,
			domain.StatusImplemented, domain.StatusImplemented, domain.ProvenanceExtractedSDD, nil,
		)
		if eerr != nil {
			continue
		}
		if _, err := b.svc.LinkEdge(ctx, LinkEdgeInput{
			ID:          edgeID,
			WorkspaceID: ws,
			FromKind:    domain.EndpointOntology,
			FromID:      fromID,
			ToKind:      domain.EndpointOntology,
			ToID:        toID,
			Kind:        domain.RelDecomposesInto,
			Status:      edgeStatus,
			Provenance:  edgeProv,
			Confidence:  defaultHierarchyConf,
			TargetHash:  targetHash,
			Metadata:    edgeMeta,
		}); err == nil {
			rep.EdgesLinked++
		}
	}
}

func (b *DeterministicBootstrapper) preserveCuratedNode(
	ctx context.Context, ws, nodeID string, defaultStatus domain.LifecycleStatus, defaultMeta map[string]string,
) (domain.LifecycleStatus, map[string]string, string, bool, error) {
	merged := make(map[string]string, len(defaultMeta)+8)
	maps.Copy(merged, defaultMeta)
	existing, err := b.svc.GetNode(ctx, ws, nodeID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return defaultStatus, merged, "", true, nil
		}
		return defaultStatus, merged, "", false, err
	}
	if existing.Status == domain.StatusProposed {
		return defaultStatus, merged, existing.Owner, true, nil
	}
	for _, k := range []string{"quarantine", "promoted_by", "promoted_at", "rejected_by", "rejected_reason", "rejected_at", "merged_into"} {
		if v, ok := existing.Metadata[k]; ok {
			merged[k] = v
		}
	}
	return existing.Status, merged, existing.Owner, false, nil
}

func (b *DeterministicBootstrapper) preserveCuratedEdge(
	ctx context.Context, ws, defaultID string,
	fromKind domain.EndpointKind, fromID string,
	toKind domain.EndpointKind, toID string,
	kind domain.RelationKind,
	nodeStatus, defaultStatus domain.LifecycleStatus,
	defaultProv domain.Provenance, defaultMeta map[string]string,
) (string, domain.LifecycleStatus, string, domain.Provenance, map[string]string, error) {
	merged := make(map[string]string, len(defaultMeta)+4)
	maps.Copy(merged, defaultMeta)
	list, err := b.svc.ListEdges(ctx, ws, domain.EdgeFilter{
		FromKind: fromKind, FromID: fromID, ToKind: toKind, ToID: toID, Kind: kind, Limit: 1,
	})
	if err != nil {
		return defaultID, defaultStatus, "", defaultProv, merged, err
	}
	var existing *domain.OntologyEdge
	if len(list) > 0 {
		existing = &list[0]
	} else if e, gerr := b.svc.GetEdge(ctx, ws, defaultID); gerr == nil {
		existing = &e
	} else if !errors.Is(gerr, domain.ErrNotFound) {
		return defaultID, defaultStatus, "", defaultProv, merged, gerr
	}
	if nodeStatus == domain.StatusDeprecated {
		edgeID, targetHash, prov := defaultID, "", defaultProv
		if existing != nil {
			edgeID, targetHash = existing.ID, existing.TargetHash
			if existing.Provenance != "" {
				prov = existing.Provenance
			}
			for _, k := range []string{"verified_at", "verified_by"} {
				if v, ok := existing.Metadata[k]; ok {
					merged[k] = v
				}
			}
		}
		delete(merged, "quarantine")
		return edgeID, domain.StatusDeprecated, targetHash, prov, merged, nil
	}
	if existing == nil || existing.Status == domain.StatusProposed {
		return defaultID, defaultStatus, "", defaultProv, merged, nil
	}
	prov := defaultProv
	if existing.Provenance != "" {
		prov = existing.Provenance
	}
	for _, k := range []string{"verified_at", "verified_by", "quarantine"} {
		if v, ok := existing.Metadata[k]; ok {
			merged[k] = v
		}
	}
	if existing.Status == domain.StatusVerified || existing.Status == domain.StatusImplemented || existing.Status == domain.StatusDrifted || existing.Status == domain.StatusDeprecated {
		delete(merged, "quarantine")
	}
	return existing.ID, existing.Status, existing.TargetHash, prov, merged, nil
}

func securityRoleTitle(role string) string {
	switch role {
	case "http_handler":
		return "HTTP handler boundary controls"
	case "db_access":
		return "Database access boundary controls"
	case "secret_read":
		return "Secret read boundary controls"
	default:
		return "Security role boundary: " + role
	}
}

func slugID(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
