package dmapp_test

// query_service_test.go — unit tests for QueryService.
//
// Fakes already declared in fakes_test.go (same package dmapp_test) that are
// reused here without redeclaration:
//   fakeEmbedder       — inference.Embedder (Embed/Dimensions)
//
// New fakes are prefixed with "query" to avoid name collisions.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// ---------------------------------------------------------------------------
// query-prefixed fakes
// ---------------------------------------------------------------------------

// queryEntityStore is an in-memory EntityReader + EntityQuerier.
type queryEntityStore struct {
	data map[string]domainmap.CodeEntity // key: workspaceID+"|"+fqn
}

func newQueryEntityStore(entities ...domainmap.CodeEntity) *queryEntityStore {
	s := &queryEntityStore{data: make(map[string]domainmap.CodeEntity)}
	for _, e := range entities {
		s.data[e.WorkspaceID+"|"+e.FQN] = e
	}
	return s
}

func (s *queryEntityStore) Get(_ context.Context, fqn, workspaceID string) (domainmap.CodeEntity, error) {
	if e, ok := s.data[workspaceID+"|"+fqn]; ok {
		return e, nil
	}
	return domainmap.CodeEntity{}, domainmap.ErrNotFound
}

func (s *queryEntityStore) List(_ context.Context, workspaceID string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0)
	for _, e := range s.data {
		if e.WorkspaceID == workspaceID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *queryEntityStore) ListByFile(_ context.Context, workspaceID, file string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0)
	for _, e := range s.data {
		if e.WorkspaceID == workspaceID && e.File == file {
			out = append(out, e)
		}
	}
	return out, nil
}

// Query v1: "kind:<x>" or substring on FQN. Minimal for testing.
func (s *queryEntityStore) Query(_ context.Context, workspaceID, query string) ([]domainmap.CodeEntity, error) {
	return s.List(context.Background(), workspaceID)
}

// queryRelationStore is an in-memory RelationReader + RelationQuerier.
type queryRelationStore struct {
	relations []domainmap.Relation
}

func newQueryRelationStore(rels ...domainmap.Relation) *queryRelationStore {
	return &queryRelationStore{relations: rels}
}

func (s *queryRelationStore) Get(_ context.Context, from, to string, kind domainmap.RelationKind) (domainmap.Relation, error) {
	for _, r := range s.relations {
		if r.From == from && r.To == to && r.Kind == kind {
			return r, nil
		}
	}
	return domainmap.Relation{}, domainmap.ErrNotFound
}

func (s *queryRelationStore) List(_ context.Context, workspaceID string) ([]domainmap.Relation, error) {
	out := make([]domainmap.Relation, 0)
	for _, r := range s.relations {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *queryRelationStore) Query(_ context.Context, workspaceID, _ string) ([]domainmap.Relation, error) {
	return s.List(context.Background(), workspaceID)
}

// queryRelationStoreErr is a RelationReader/RelationQuerier whose List always
// fails — used to prove Implementors surfaces a genuine repo/DB error rather
// than masking it as ErrTypeCheckRequired.
type queryRelationStoreErr struct{ err error }

func (s *queryRelationStoreErr) Get(_ context.Context, _, _ string, _ domainmap.RelationKind) (domainmap.Relation, error) {
	return domainmap.Relation{}, s.err
}
func (s *queryRelationStoreErr) List(_ context.Context, _ string) ([]domainmap.Relation, error) {
	return nil, s.err
}
func (s *queryRelationStoreErr) Query(_ context.Context, _, _ string) ([]domainmap.Relation, error) {
	return nil, s.err
}

// queryFakeVectorStore has a configurable Search result (unlike fakeVectorStore
// whose Search always returns nil). Upsert is a no-op.
type queryFakeVectorStore struct {
	matches   []vector.Match
	searchErr error
	namespace string // last namespace passed to SearchInWorkspace
}

func (s *queryFakeVectorStore) Upsert(_ context.Context, _ ...vector.Embedding) error {
	return nil
}
func (s *queryFakeVectorStore) Search(_ context.Context, workspaceID string, _ []float32, _ int) ([]vector.Match, error) {
	if s.searchErr != nil {
		return nil, s.searchErr
	}
	// Mimic the real store's SQL workspace predicate so the unit test exercises
	// the scoping contract (the production scoping now lives in SQL, not in a Go
	// post-filter in QueryService).
	out := make([]vector.Match, 0, len(s.matches))
	for _, m := range s.matches {
		if m.Metadata["workspace"] == workspaceID {
			out = append(out, m)
		}
	}
	return out, nil
}

// SearchInWorkspace applies the same workspace predicate as Search and records the
// namespace it was asked for, so tests can pin that the query is code-only.
func (s *queryFakeVectorStore) SearchInWorkspace(ctx context.Context, workspaceID, namespace string, q []float32, k int) ([]vector.Match, error) {
	s.namespace = namespace
	return s.Search(ctx, workspaceID, q, k)
}

func (s *queryFakeVectorStore) SearchInNamespace(_ context.Context, _ string, _ []float32, _ int) ([]vector.Match, error) {
	return nil, s.searchErr
}
func (s *queryFakeVectorStore) LatestIndexedAt(_ context.Context, _, _, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

const queryWS = "ws-q"

func qEntity(fqn string, kind domainmap.EntityKind) domainmap.CodeEntity {
	e, _ := domainmap.NewCodeEntity(fqn, kind, fqn, "pkg", "f.go", 1, queryWS, "", nil)
	return e
}

// qRelation builds a plain, UNVERIFIED relation (Confidence=ConfidenceExtracted,
// no Metadata) — matching what ANY syntax-based extractor emits (tree-sitter
// OR regex), including a tree-sitter "implements" edge that is textually
// certain but never confirmed by a type-checker.
func qRelation(from, to string, kind domainmap.RelationKind) domainmap.Relation {
	return domainmap.Relation{
		WorkspaceID: queryWS,
		From:        from,
		To:          to,
		Kind:        kind,
		Confidence:  domainmap.ConfidenceExtracted,
	}
}

// qVerifiedRelation is qRelation with Metadata marking it as genuinely
// type-checker-verified (domainmap.VerifiedByTypeCheck) — matching ONLY
// what internal/infra/extractor/typecheck_pass.go emits for "implements"
// edges. This, not Confidence, is what query_service.Implementors trusts
// (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS round-2 review Critical).
func qVerifiedRelation(from, to string, kind domainmap.RelationKind) domainmap.Relation {
	r := qRelation(from, to, kind)
	r.Metadata = map[string]string{domainmap.MetadataKeyVerifiedBy: domainmap.VerifiedByTypeCheck}
	return r
}

// buildQuerySvc wires up a QueryService with the supplied stores.
func buildQuerySvc(
	es *queryEntityStore,
	rs domainmap.RelationReader,
	vs *queryFakeVectorStore,
) *dmapp.QueryService {
	emb := &fakeEmbedder{}
	rq, _ := rs.(domainmap.RelationQuerier)
	return dmapp.NewQueryService(es, es, rs, rq, vs, emb)
}

// ---------------------------------------------------------------------------
// List
// ---------------------------------------------------------------------------

func TestQueryService_List(t *testing.T) {
	es := newQueryEntityStore(
		qEntity("pkg.A", domainmap.EntityKindFunc),
		qEntity("pkg.B", domainmap.EntityKindStruct),
	)
	svc := buildQuerySvc(es, newQueryRelationStore(), &queryFakeVectorStore{})

	list, err := svc.List(context.Background(), queryWS)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("List: want 2 entities, got %d", len(list))
	}
}

func TestQueryService_List_Empty(t *testing.T) {
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), &queryFakeVectorStore{})
	list, err := svc.List(context.Background(), queryWS)
	if err != nil {
		t.Fatalf("List empty: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("List empty: want 0, got %d", len(list))
	}
}

// ---------------------------------------------------------------------------
// WhereIs
// ---------------------------------------------------------------------------

func TestQueryService_WhereIs_Found(t *testing.T) {
	e := qEntity("pkg.Handler", domainmap.EntityKindStruct)
	es := newQueryEntityStore(e)
	svc := buildQuerySvc(es, newQueryRelationStore(), &queryFakeVectorStore{})

	got, err := svc.WhereIs(context.Background(), queryWS, "pkg.Handler")
	if err != nil {
		t.Fatalf("WhereIs: %v", err)
	}
	if got.FQN != "pkg.Handler" {
		t.Errorf("WhereIs: got FQN=%q, want %q", got.FQN, "pkg.Handler")
	}
}

func TestQueryService_WhereIs_ErrNotFound(t *testing.T) {
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), &queryFakeVectorStore{})

	_, err := svc.WhereIs(context.Background(), queryWS, "nonexistent.FQN")
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("WhereIs missing: want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// SemanticSearch
// ---------------------------------------------------------------------------

func TestQueryService_SemanticSearch_FiltersWorkspace(t *testing.T) {
	// Two matches: one from our workspace, one from another.
	e := qEntity("pkg.Svc", domainmap.EntityKindInterface)
	es := newQueryEntityStore(e)

	vs := &queryFakeVectorStore{
		matches: []vector.Match{
			{
				ID:    "emb:" + queryWS + ":pkg.Svc",
				Score: 0.95,
				Metadata: map[string]string{
					"fqn":       "pkg.Svc",
					"workspace": queryWS, // correct workspace
					"kind":      "interface",
				},
			},
			{
				ID:    "emb:other-ws:pkg.Other",
				Score: 0.90,
				Metadata: map[string]string{
					"fqn":       "pkg.Other",
					"workspace": "other-ws", // different workspace → must be filtered
					"kind":      "struct",
				},
			},
		},
	}

	svc := buildQuerySvc(es, newQueryRelationStore(), vs)

	results, err := svc.SemanticSearch(context.Background(), queryWS, "service handler", 5)
	if err != nil {
		t.Fatalf("SemanticSearch: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("SemanticSearch: want 1 result (filtered), got %d", len(results))
	}
	if results[0].Entity.FQN != "pkg.Svc" {
		t.Errorf("SemanticSearch: unexpected entity %q", results[0].Entity.FQN)
	}
	if results[0].Score != 0.95 {
		t.Errorf("SemanticSearch: score=%v, want 0.95", results[0].Score)
	}
}

func TestQueryService_SemanticSearch_SkipsStaleEmbedding(t *testing.T) {
	// Match has valid workspace but its FQN no longer exists in EntityReader.
	vs := &queryFakeVectorStore{
		matches: []vector.Match{
			{
				ID:    "emb:" + queryWS + ":stale.FQN",
				Score: 0.80,
				Metadata: map[string]string{
					"fqn":       "stale.FQN",
					"workspace": queryWS,
				},
			},
		},
	}
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), vs)

	results, err := svc.SemanticSearch(context.Background(), queryWS, "query", 5)
	if err != nil {
		t.Fatalf("SemanticSearch stale: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("SemanticSearch stale: want 0 results (stale skipped), got %d", len(results))
	}
}

// The k hits must come from the workspace's code vectors: its vault, kb and tip
// vectors share the workspace and would otherwise take result slots.
func TestQueryService_SemanticSearch_SearchesTheCodeNamespaceOnly(t *testing.T) {
	vs := &queryFakeVectorStore{}
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), vs)
	if _, err := svc.SemanticSearch(context.Background(), queryWS, "query", 3); err != nil {
		t.Fatalf("SemanticSearch: %v", err)
	}
	if vs.namespace != domainmap.EntityVectorNamespace {
		t.Errorf("searched namespace %q, want %q", vs.namespace, domainmap.EntityVectorNamespace)
	}
}

func TestQueryService_SemanticSearch_EmptyQueryError(t *testing.T) {
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), &queryFakeVectorStore{})
	_, err := svc.SemanticSearch(context.Background(), queryWS, "", 3)
	if err == nil {
		t.Error("SemanticSearch empty query: expected error, got nil")
	}
}

func TestQueryService_SemanticSearch_InvalidKError(t *testing.T) {
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), &queryFakeVectorStore{})
	_, err := svc.SemanticSearch(context.Background(), queryWS, "query", 0)
	if err == nil {
		t.Error("SemanticSearch k=0: expected error, got nil")
	}
}

func TestQueryService_SemanticSearch_OrderPreserved(t *testing.T) {
	// Matches returned in descending score order; hydration must preserve that order.
	e1 := qEntity("pkg.Alpha", domainmap.EntityKindFunc)
	e2 := qEntity("pkg.Beta", domainmap.EntityKindFunc)
	es := newQueryEntityStore(e1, e2)

	vs := &queryFakeVectorStore{
		matches: []vector.Match{
			{Score: 0.99, Metadata: map[string]string{"workspace": queryWS, "fqn": "pkg.Alpha"}},
			{Score: 0.75, Metadata: map[string]string{"workspace": queryWS, "fqn": "pkg.Beta"}},
		},
	}

	svc := buildQuerySvc(es, newQueryRelationStore(), vs)
	results, err := svc.SemanticSearch(context.Background(), queryWS, "func", 2)
	if err != nil {
		t.Fatalf("SemanticSearch order: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %d", len(results))
	}
	if results[0].Score < results[1].Score {
		t.Errorf("scores not in descending order: [0]=%v [1]=%v", results[0].Score, results[1].Score)
	}
}

// ---------------------------------------------------------------------------
// Implementors
//
// Trust is decided PER EDGE via Relation.Confidence, not per-scope via
// ScopeState.Language/Mode (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS, resíduo 2
// — redesigned after round-4 review found the scope/language gate rejected
// Language="", the documented "extract all languages" default and the
// common case for any workspace with no DomainRoot registered, making
// Implementors permanently unusable for it).
// ---------------------------------------------------------------------------

// TestQueryService_Implementors_TypeCheckVerifiedEdgesTrusted is the
// regression test for the round-4 review Critical: qVerifiedRelation edges
// (Metadata-marked, matching typecheck_pass.go) are trusted with NO
// scope/language setup at all — the common no-DomainRoot-registered case
// works.
func TestQueryService_Implementors_TypeCheckVerifiedEdgesTrusted(t *testing.T) {
	ifaceFQN := "pkg.Repo"
	implA := qEntity("pkg.PgRepo", domainmap.EntityKindStruct)
	implB := qEntity("pkg.MemRepo", domainmap.EntityKindStruct)
	es := newQueryEntityStore(implA, implB)

	rs := newQueryRelationStore(
		qVerifiedRelation("pkg.PgRepo", ifaceFQN, domainmap.RelationKindImplements),
		qVerifiedRelation("pkg.MemRepo", ifaceFQN, domainmap.RelationKindImplements),
		qVerifiedRelation("pkg.PgRepo", "other.Interface", domainmap.RelationKindImplements), // different iface
	)

	svc := buildQuerySvc(es, rs, &queryFakeVectorStore{})
	impls, err := svc.Implementors(context.Background(), queryWS, ifaceFQN)
	if err != nil {
		t.Fatalf("Implementors: %v", err)
	}
	if len(impls) != 2 {
		t.Errorf("Implementors: want 2, got %d: %v", len(impls), impls)
	}
}

// TestQueryService_Implementors_ErrTypeCheckRequired_UnverifiedOnly is the
// direct regression test for round-2 review's Critical: an UNVERIFIED
// "implements" edge (qRelation — Confidence=ConfidenceExtracted like a
// tree-sitter parse, but NO type-checker provenance) must NOT grant trust,
// even though its Confidence is 1.0. Only Metadata[VerifiedByTypeCheck]
// does.
func TestQueryService_Implementors_ErrTypeCheckRequired_UnverifiedOnly(t *testing.T) {
	ifaceFQN := "pkg.Iface"
	rs := newQueryRelationStore(qRelation("pkg.Impl", ifaceFQN, domainmap.RelationKindImplements))
	es := newQueryEntityStore(qEntity("pkg.Impl", domainmap.EntityKindStruct))

	svc := buildQuerySvc(es, rs, &queryFakeVectorStore{})
	_, err := svc.Implementors(context.Background(), queryWS, ifaceFQN)
	if !errors.Is(err, domainmap.ErrTypeCheckRequired) {
		t.Errorf("unverified-only: want ErrTypeCheckRequired, got %v", err)
	}
	// CD-DOMAINMAP-IMPLEMENTORS-STALE-DOCS: the error message must name the
	// queried interface and scope the fix to its root, never suggest a
	// whole-workspace reanalyze.
	if err != nil && !strings.Contains(err.Error(), ifaceFQN) {
		t.Errorf("error message = %q, want it to contain the queried interfaceFQN %q", err.Error(), ifaceFQN)
	}
}

// TestQueryService_Implementors_ErrTypeCheckRequired_NoRelations covers a
// workspace where nothing has been analysed yet (or nothing implements
// interfaceFQN) — must return ErrTypeCheckRequired, not an empty success.
func TestQueryService_Implementors_ErrTypeCheckRequired_NoRelations(t *testing.T) {
	svc := buildQuerySvc(newQueryEntityStore(), newQueryRelationStore(), &queryFakeVectorStore{})

	_, err := svc.Implementors(context.Background(), "unknown-ws", "pkg.Iface")
	if !errors.Is(err, domainmap.ErrTypeCheckRequired) {
		t.Errorf("no relations: want ErrTypeCheckRequired, got %v", err)
	}
}

// TestQueryService_Implementors_ListRelationsError_PropagatesRealError
// documents the fix for a silent-swallow found in code review: a genuine
// repo/DB error must surface as such, never be masked as
// ErrTypeCheckRequired (which the caller would misread as "just re-run
// analyze with type_check").
func TestQueryService_Implementors_ListRelationsError_PropagatesRealError(t *testing.T) {
	rs := &queryRelationStoreErr{err: errors.New("db connection refused")}
	svc := buildQuerySvc(newQueryEntityStore(), rs, &queryFakeVectorStore{})

	_, err := svc.Implementors(context.Background(), queryWS, "pkg.Iface")
	if errors.Is(err, domainmap.ErrTypeCheckRequired) {
		t.Fatalf("a genuine repo error must not be masked as ErrTypeCheckRequired, got %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "db connection refused") {
		t.Errorf("want the underlying error surfaced, got %v", err)
	}
}

// TestQueryService_Implementors_MixedVerification_PolyglotWorkspace is the
// direct regression test for round-2 review's preferred design: a Go
// (type-checker-verified) edge and a tree-sitter/regex-shaped (unverified,
// Confidence=ConfidenceExtracted but no Metadata) edge for DIFFERENT
// interfaces coexist in the SAME workspace. The verified query succeeds;
// the unverified query is rejected — proving trust is decided PER EDGE by
// provenance, not by Confidence and not by any one scope poisoning (or
// clearing) the whole workspace.
func TestQueryService_Implementors_MixedVerification_PolyglotWorkspace(t *testing.T) {
	goIface, tsIface := "pkg.GoIface", "pkg.TSIface"
	es := newQueryEntityStore(
		qEntity("pkg.GoImpl", domainmap.EntityKindStruct),
		qEntity("pkg.TSImpl", domainmap.EntityKindStruct),
	)
	rs := newQueryRelationStore(
		qVerifiedRelation("pkg.GoImpl", goIface, domainmap.RelationKindImplements), // Go, type-checker-verified
		qRelation("pkg.TSImpl", tsIface, domainmap.RelationKindImplements),         // TS tree-sitter, syntax-only
	)
	svc := buildQuerySvc(es, rs, &queryFakeVectorStore{})

	impls, err := svc.Implementors(context.Background(), queryWS, goIface)
	if err != nil {
		t.Fatalf("go interface: want success, got %v", err)
	}
	if len(impls) != 1 || impls[0].FQN != "pkg.GoImpl" {
		t.Errorf("go interface: want [pkg.GoImpl], got %v", impls)
	}

	if _, err := svc.Implementors(context.Background(), queryWS, tsIface); !errors.Is(err, domainmap.ErrTypeCheckRequired) {
		t.Errorf("ts interface: want ErrTypeCheckRequired, got %v", err)
	}
}

func TestQueryService_Implementors_StaleEdgeSkipped(t *testing.T) {
	// A relation points to an FQN that no longer exists in dm_entities.
	ifaceFQN := "pkg.Iface"
	rs := newQueryRelationStore(
		qVerifiedRelation("stale.Impl", ifaceFQN, domainmap.RelationKindImplements),
	)

	svc := buildQuerySvc(newQueryEntityStore(), rs, &queryFakeVectorStore{})
	impls, err := svc.Implementors(context.Background(), queryWS, ifaceFQN)
	if err != nil {
		t.Fatalf("Implementors stale: %v", err)
	}
	if len(impls) != 0 {
		t.Errorf("Implementors stale: want 0 (stale edge skipped), got %d", len(impls))
	}
}
