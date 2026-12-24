package dmapp

import (
	"context"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// briefTopN is the maximum number of packages returned in Brief.TopPackages.
const briefTopN = 5

// ---------------------------------------------------------------------------
// Output types
// ---------------------------------------------------------------------------

// BaselineDiff is the result of comparing the current (newest) workspace
// snapshot against a designated baseline snapshot.
type BaselineDiff struct {
	// EntityDelta = Current.EntityCount - Baseline.EntityCount.
	EntityDelta int
	// RelationDelta = Current.RelationCount - Baseline.RelationCount.
	RelationDelta int
	// Baseline is the snapshot identified by the caller-supplied baselineID.
	Baseline domainmap.Snapshot
	// Current is the most recent snapshot for the workspace.
	Current domainmap.Snapshot
}

// Brief is a lightweight aggregate summary of a workspace's code-map state.
// It is cheap to compute (requires only EntityReader.List and RelationReader.List)
// and suitable for a dashboard or card-context header.
type Brief struct {
	// TotalEntities is the total number of CodeEntity records in the workspace.
	TotalEntities int
	// EntityByKind maps each EntityKind to its entity count.
	EntityByKind map[domainmap.EntityKind]int
	// TopPackages lists the top-briefTopN packages ordered by entity count
	// (descending). Ties are broken alphabetically for determinism.
	TopPackages []PackageCount
	// TotalRelations is the total number of Relation records in the workspace.
	TotalRelations int
	// RelationByKind maps each RelationKind to its relation count.
	RelationByKind map[domainmap.RelationKind]int
	// Ontology summarizes mapped ontology rules, invariants, and unmapped critical symbols.
	Ontology *OntologyBriefSummary `json:"ontology,omitempty"`
}

// PackageCount pairs a package import path with the number of entities
// declared in it.
type PackageCount struct {
	Package string
	Count   int
}

// ---------------------------------------------------------------------------
// ReportService
// ---------------------------------------------------------------------------

// ReportService provides read-only analytical views over the domain-map data
// for a workspace. It delegates all I/O to domain ports (DIP); no concrete
// adapter is imported.
type ReportService struct {
	entities  domainmap.EntityReader
	relations domainmap.RelationReader
	snapshots domainmap.SnapshotRepo
	onto      OntologyBriefReader
}

// NewReportService constructs a ReportService wired to the supplied ports.
func NewReportService(
	entities domainmap.EntityReader,
	relations domainmap.RelationReader,
	snapshots domainmap.SnapshotRepo,
) *ReportService {
	return &ReportService{
		entities:  entities,
		relations: relations,
		snapshots: snapshots,
	}
}

// WithOntologyReader wires an optional ontology reader for ContextBrief and CardContext enrichment.
func (s *ReportService) WithOntologyReader(onto OntologyBriefReader) *ReportService {
	s.onto = onto
	return s
}

// SnapshotReport returns the most recent snapshot for ws.
// SnapshotRepo.List is expected to return records ordered by CreatedAt DESC,
// so index 0 is the newest. Returns domainmap.ErrNotFound when no snapshots
// exist.
func (s *ReportService) SnapshotReport(ctx context.Context, ws string) (domainmap.Snapshot, error) {
	snaps, err := s.snapshots.List(ctx, ws)
	if err != nil {
		return domainmap.Snapshot{}, fmt.Errorf("report_service: snapshot_report %q: %w", ws, err)
	}
	if len(snaps) == 0 {
		return domainmap.Snapshot{}, domainmap.ErrNotFound
	}
	return snaps[0], nil
}

// BaselineReport compares the current (newest) snapshot against the snapshot
// identified by baselineID. Returns domainmap.ErrNotFound when either snapshot
// cannot be located.
func (s *ReportService) BaselineReport(ctx context.Context, ws, baselineID string) (BaselineDiff, error) {
	current, err := s.SnapshotReport(ctx, ws)
	if err != nil {
		return BaselineDiff{}, fmt.Errorf("report_service: baseline_report current %q: %w", ws, err)
	}
	baseline, err := s.snapshots.Get(ctx, baselineID, ws)
	if err != nil {
		return BaselineDiff{}, fmt.Errorf("report_service: baseline_report baseline id=%q ws=%q: %w", baselineID, ws, err)
	}
	return BaselineDiff{
		EntityDelta:   current.EntityCount - baseline.EntityCount,
		RelationDelta: current.RelationCount - baseline.RelationCount,
		Baseline:      baseline,
		Current:       current,
	}, nil
}

// CardContext returns the entities whose File field appears in the files slice,
// deduplicated by FQN. Returns an empty non-nil slice when no entities match.
// Intended for v1 card-context flows where the caller supplies a list of
// changed files.
func (s *ReportService) CardContext(ctx context.Context, ws string, files []string) ([]domainmap.CodeEntity, error) {
	all, err := s.entities.List(ctx, ws)
	if err != nil {
		return nil, fmt.Errorf("report_service: card_context %q: %w", ws, err)
	}

	fileSet := make(map[string]struct{}, len(files))
	for _, f := range files {
		fileSet[f] = struct{}{}
	}

	seen := make(map[string]struct{})
	out := make([]domainmap.CodeEntity, 0)
	for _, e := range all {
		if _, inFiles := fileSet[e.File]; !inFiles {
			continue
		}
		if _, dup := seen[e.FQN]; dup {
			continue
		}
		seen[e.FQN] = struct{}{}
		out = append(out, e)
	}
	return out, nil
}

// ContextBrief returns a Brief aggregate for ws: total entity and relation
// counts, breakdowns by Kind, and the top-briefTopN packages by entity count.
func (s *ReportService) ContextBrief(ctx context.Context, ws string) (Brief, error) {
	entities, err := s.entities.List(ctx, ws)
	if err != nil {
		return Brief{}, fmt.Errorf("report_service: context_brief entities %q: %w", ws, err)
	}
	relations, err := s.relations.List(ctx, ws)
	if err != nil {
		return Brief{}, fmt.Errorf("report_service: context_brief relations %q: %w", ws, err)
	}

	brief := Brief{
		TotalEntities:  len(entities),
		EntityByKind:   make(map[domainmap.EntityKind]int),
		TotalRelations: len(relations),
		RelationByKind: make(map[domainmap.RelationKind]int),
	}

	pkgCounts := make(map[string]int)
	for _, e := range entities {
		brief.EntityByKind[e.Kind]++
		pkgCounts[e.Package]++
	}
	for _, r := range relations {
		brief.RelationByKind[r.Kind]++
	}

	brief.TopPackages = reportTopPackages(pkgCounts, briefTopN)
	if s.onto != nil {
		if ontoSummary, oerr := s.onto.WorkspaceOntologyBrief(ctx, ws, entities); oerr == nil && ontoSummary != nil {
			brief.Ontology = ontoSummary
		}
	}
	return brief, nil
}

// Federate is a stub that always returns domainmap.ErrFederateNotSupported.
// Full cross-language federation is handled by CompositeExtractor in the infra
// layer; ReportService does not perform extraction.
func (s *ReportService) Federate(_ context.Context, _ string, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return domainmap.ExtractResult{}, domainmap.ErrFederateNotSupported
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// reportTopPackages returns the top-n packages by entity count, sorted
// descending. Ties are broken alphabetically by package path for determinism.
func reportTopPackages(counts map[string]int, n int) []PackageCount {
	all := make([]PackageCount, 0, len(counts))
	for pkg, cnt := range counts {
		all = append(all, PackageCount{Package: pkg, Count: cnt})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count // descending by count
		}
		return all[i].Package < all[j].Package // ascending by name (tie-break)
	})
	if len(all) > n {
		return all[:n]
	}
	return all
}
