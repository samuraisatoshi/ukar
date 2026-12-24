package dmapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ActiveWorkUnit projects an in-progress Card/CardTask contract into domainmap without importing kanban.
type ActiveWorkUnit struct {
	CardID            string
	TaskID            string
	UnitName          string
	UnitType          string
	ImplementsRules   []string
	InvariantsRef     []string
	TargetsCapability string
	AddressesProblems []string
}

// ICGResourceRef projects an ICG infrastructure entity for code-to-infra bridge matching.
type ICGResourceRef struct {
	ID     string
	TypeID string
	Name   string
	Env    string
}

// OntologyEnrichmentSink receives bottom-up AST, active-work, verification, and ICG ontology updates.
type OntologyEnrichmentSink interface {
	ListActiveWorkUnits(ctx context.Context, workspaceID string) ([]ActiveWorkUnit, error)
	ListICGResources(ctx context.Context, workspaceID string) ([]ICGResourceRef, error)
	RecordCodeTagBinding(ctx context.Context, workspaceID string, tag domainmap.OntologyTag, targetHash string) error
	PromoteUnitBinding(ctx context.Context, workspaceID string, unit ActiveWorkUnit, entity domainmap.CodeEntity) error
	PromoteTestVerification(ctx context.Context, workspaceID string, targetFQN string, targetHash string, testEntity domainmap.CodeEntity) error
	LinkCodeToICG(ctx context.Context, workspaceID string, entity domainmap.CodeEntity, icgID, relationKind, evidence string) error
}

// OntologyRef summarizes one ontology concept affected by or governing code entities.
type OntologyRef struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Criticality string `json:"criticality,omitempty"`
}

// BusinessImpact enriches technical impact and card context results with business lineage.
type BusinessImpact struct {
	BusinessRules       []OntologyRef `json:"business_rules,omitempty"`
	Invariants          []OntologyRef `json:"invariants,omitempty"`
	Objectives          []OntologyRef `json:"objectives,omitempty"`
	Capabilities        []OntologyRef `json:"capabilities,omitempty"`
	Problems            []OntologyRef `json:"problems,omitempty"`
	Decisions           []OntologyRef `json:"decisions,omitempty"`
	VerificationTargets []string      `json:"verification_targets,omitempty"`
	ICGTargets          []string      `json:"icg_targets,omitempty"`
}

// OntologyBriefSummary adds workspace ontology counts and unmapped-critical counts to ContextBrief.
type OntologyBriefSummary struct {
	TotalNodes              int            `json:"total_nodes"`
	TotalEdges              int            `json:"total_edges"`
	DriftedEdges            int            `json:"drifted_edges"`
	NodesByKind             map[string]int `json:"nodes_by_kind,omitempty"`
	EdgesByStatus           map[string]int `json:"edges_by_status,omitempty"`
	MappedCodeEntities      int            `json:"mapped_code_entities"`
	UnmappedCriticalSymbols int            `json:"unmapped_critical_symbols"`
}

// OntologyImpactReader resolves business impact for a set of code FQNs.
type OntologyImpactReader interface {
	ResolveBusinessImpact(ctx context.Context, workspaceID string, fqns []string) (*BusinessImpact, error)
}

// OntologyBriefReader resolves workspace ontology coverage summaries and card-context lineage.
type OntologyBriefReader interface {
	WorkspaceOntologyBrief(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (*OntologyBriefSummary, error)
	CardOntologySummary(ctx context.Context, workspaceID string, entities []domainmap.CodeEntity) (*BusinessImpact, error)
}

// StructuredCorrelationReader returns structured doc IDs (epic/card/cardtask) linked per package path.
type StructuredCorrelationReader interface {
	LinkedDocIDsByPackage(ctx context.Context, workspaceID string) (map[string][]string, error)
}
