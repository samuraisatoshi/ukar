package dmapp_test

// Fakes and helpers shared with query_service_test.go live in fakes_test.go
// (split out — LOC guardrail).

import (
	"context"
	"errors"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestAnalyze_RelationsGetWorkspaceID verifies that relations are stamped with opts.WorkspaceID.
func TestAnalyze_RelationsGetWorkspaceID(t *testing.T) {
	h := newHarness(5000)
	opts := defaultOpts()

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("pkg.A", domainmap.EntityKindFunc)},
		Relations: []domainmap.Relation{
			makeRelation("pkg.A", "pkg.B", domainmap.RelationKindCalls),
		},
	}

	if _, err := h.svc.Analyze(context.Background(), opts); err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if len(h.uow.relations) != 1 {
		t.Fatalf("want 1 saved relation, got %d", len(h.uow.relations))
	}
	if got := h.uow.relations[0].WorkspaceID; got != opts.WorkspaceID {
		t.Errorf("relation WorkspaceID: got %q, want %q", got, opts.WorkspaceID)
	}
}

// TestAnalyze_DifferentRootsProduceDifferentScopeKeys is the regression test
// for the EP-DOMAINMAP-MULTI-ROOT critical finding: AnalyzeService.Analyze
// must compute scope.ScopeKey from opts (Root/Language/Mode), matching
// domainmap.ComputeScopeKey exactly — without this, every Analyze call for a
// workspace collapsed into a single empty-scope_key row and a second root's
// prune deleted the first root's entities (verified at the storage layer in
// CD-DOMAINMAP-SCOPE-KEY-PERSIST; this test verifies the SERVICE actually
// computes the key that makes that storage-layer fix reachable).
func TestAnalyze_DifferentRootsProduceDifferentScopeKeys(t *testing.T) {
	uow := &fakeUnitOfWork{}
	svc := dmapp.NewAnalyzeService(&fakeExtractor{}, uow, dmapp.Config{})

	optsA := domainmap.ExtractOptions{WorkspaceID: "ws", Root: "/repo/backend", Language: "go", Mode: domainmap.ExtractModeSyntax}
	if _, err := svc.Analyze(context.Background(), optsA); err != nil {
		t.Fatalf("Analyze A: %v", err)
	}
	scopeKeyA := uow.scope.ScopeKey
	if scopeKeyA == "" {
		t.Fatal("ScopeKey must not be empty for a real Root — this is the exact bug: empty ScopeKey collapses every scope into one row")
	}
	if want := domainmap.ComputeScopeKey(optsA.Root, optsA.Language, optsA.Mode); scopeKeyA != want {
		t.Errorf("scope A ScopeKey = %q, want %q", scopeKeyA, want)
	}

	optsB := domainmap.ExtractOptions{WorkspaceID: "ws", Root: "/repo/frontend", Language: "typescript", Mode: domainmap.ExtractModeSyntax}
	if _, err := svc.Analyze(context.Background(), optsB); err != nil {
		t.Fatalf("Analyze B: %v", err)
	}
	scopeKeyB := uow.scope.ScopeKey
	if want := domainmap.ComputeScopeKey(optsB.Root, optsB.Language, optsB.Mode); scopeKeyB != want {
		t.Errorf("scope B ScopeKey = %q, want %q", scopeKeyB, want)
	}

	if scopeKeyA == scopeKeyB {
		t.Errorf("different roots must produce different ScopeKeys, both got %q", scopeKeyA)
	}
}

// TestAnalyze_SnapshotUsesInjectedClock verifies saveSnapshot stamps CreatedAt from the Clock port.
func TestAnalyze_SnapshotUsesInjectedClock(t *testing.T) {
	ts := time.Date(2026, 5, 30, 12, 0, 0, 0, time.UTC)
	uow := &fakeUnitOfWork{}
	svc := dmapp.NewAnalyzeService(
		&fakeExtractor{result: domainmap.ExtractResult{
			Entities: []domainmap.CodeEntity{makeEntity("pkg.A", domainmap.EntityKindFunc)},
		}},
		uow,
		dmapp.Config{Clock: fixedClock{t: ts}},
	)

	snap, err := svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !snap.CreatedAt.Equal(ts) {
		t.Errorf("returned snapshot CreatedAt: got %v, want %v", snap.CreatedAt, ts)
	}
	if !uow.snap.CreatedAt.Equal(ts) {
		t.Errorf("persisted snapshot CreatedAt: got %v, want %v", uow.snap.CreatedAt, ts)
	}
}

// TestAnalyze_EntitiesGetWorkspaceID verifies that entities are stamped.
func TestAnalyze_EntitiesGetWorkspaceID(t *testing.T) {
	h := newHarness(5000)
	opts := defaultOpts()

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("pkg.Svc", domainmap.EntityKindInterface)},
	}

	if _, err := h.svc.Analyze(context.Background(), opts); err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if got := h.uow.entities[0].WorkspaceID; got != opts.WorkspaceID {
		t.Errorf("entity WorkspaceID: got %q, want %q", got, opts.WorkspaceID)
	}
}

// TestAnalyze_DoesNotEmbedInline verifies EP-118 W1: Analyze persists the graph
// WITHOUT embedding — entities keep an empty EmbeddingID (pending) and no vector
// is upserted on the analyze path (embedding is deferred to the background worker).
func TestAnalyze_DoesNotEmbedInline(t *testing.T) {
	h := newHarness(5000)

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{
			makeEntity("pkg.Foo", domainmap.EntityKindFunc),
			makeEntity("pkg.Bar", domainmap.EntityKindStruct),
		},
	}

	if _, err := h.svc.Analyze(context.Background(), defaultOpts()); err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if len(h.uow.entities) != 2 {
		t.Fatalf("graph must persist 2 entities; got %d", len(h.uow.entities))
	}
	for _, saved := range h.uow.entities {
		if saved.EmbeddingID != "" {
			t.Errorf("entity %q must be pending (empty EmbeddingID); got %q", saved.FQN, saved.EmbeddingID)
		}
	}
}

// TestAnalyze_SnapshotCountsCorrect checks entity and relation counts in the snapshot.
func TestAnalyze_SnapshotCountsCorrect(t *testing.T) {
	h := newHarness(5000)

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{
			makeEntity("p.A", domainmap.EntityKindFunc),
			makeEntity("p.B", domainmap.EntityKindFunc),
			makeEntity("p.C", domainmap.EntityKindFunc),
		},
		Relations: []domainmap.Relation{
			makeRelation("p.A", "p.B", domainmap.RelationKindCalls),
			makeRelation("p.B", "p.C", domainmap.RelationKindCalls),
		},
	}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if snap.EntityCount != 3 {
		t.Errorf("EntityCount: got %d, want 3", snap.EntityCount)
	}
	if snap.RelationCount != 2 {
		t.Errorf("RelationCount: got %d, want 2", snap.RelationCount)
	}
	if snap.CountOnly {
		t.Errorf("CountOnly should be false for counts under limit")
	}
}

// TestAnalyze_CountOnlyWhenOverLimit verifies CountOnly=true when count > limit.
func TestAnalyze_CountOnlyWhenOverLimit(t *testing.T) {
	h := newHarness(1) // limit of 1

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{
			makeEntity("p.A", domainmap.EntityKindFunc),
			makeEntity("p.B", domainmap.EntityKindFunc), // 2 > 1 → CountOnly
		},
	}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !snap.CountOnly {
		t.Errorf("CountOnly: want true when count exceeds limit, got false")
	}
}

// TestAnalyze_ScopeStateSaved verifies ScopeState is saved with the correct Mode.
func TestAnalyze_ScopeStateSaved(t *testing.T) {
	h := newHarness(5000)
	opts := defaultOpts()
	opts.Mode = domainmap.ExtractModeTypeCheck

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("p.X", domainmap.EntityKindFunc)},
	}

	if _, err := h.svc.Analyze(context.Background(), opts); err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if h.uow.scope.WorkspaceID != opts.WorkspaceID {
		t.Errorf("ScopeState.WorkspaceID: got %q, want %q", h.uow.scope.WorkspaceID, opts.WorkspaceID)
	}
	if h.uow.scope.LastMode != domainmap.ExtractModeTypeCheck {
		t.Errorf("ScopeState.LastMode: got %q, want %q", h.uow.scope.LastMode, domainmap.ExtractModeTypeCheck)
	}
}

// TestAnalyze_SetsContentHash verifies EP-118 W3: Analyze fingerprints each
// entity (non-empty ContentHash) so persistence can skip re-embedding unchanged
// entities. The hash is deterministic for the same kind+fqn.
func TestAnalyze_SetsContentHash(t *testing.T) {
	h := newHarness(5000)
	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{
			makeEntity("pkg.Foo", domainmap.EntityKindFunc),
			makeEntity("pkg.Bar", domainmap.EntityKindStruct),
		},
	}
	if _, err := h.svc.Analyze(context.Background(), defaultOpts()); err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	seen := map[string]string{}
	for _, e := range h.uow.entities {
		if e.ContentHash == "" {
			t.Errorf("entity %q has empty ContentHash", e.FQN)
		}
		seen[e.FQN] = e.ContentHash
	}
	// Re-analyze produces the same hashes (deterministic → no spurious re-embed).
	h2 := newHarness(5000)
	h2.ex.result = h.ex.result
	if _, err := h2.svc.Analyze(context.Background(), defaultOpts()); err != nil {
		t.Fatalf("Analyze#2: %v", err)
	}
	for _, e := range h2.uow.entities {
		if seen[e.FQN] != e.ContentHash {
			t.Errorf("ContentHash for %q not deterministic: %q vs %q", e.FQN, seen[e.FQN], e.ContentHash)
		}
	}
}

// TestAnalyze_SnapshotIDIsNonEmpty checks that the returned Snapshot has a non-empty ID.
func TestAnalyze_SnapshotIDIsNonEmpty(t *testing.T) {
	h := newHarness(5000)
	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("p.Z", domainmap.EntityKindFunc)},
	}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if snap.ID == "" {
		t.Error("Snapshot.ID must not be empty")
	}
}

// TestAnalyze_ExtractorErrorPropagates verifies that an extractor failure is propagated.
func TestAnalyze_ExtractorErrorPropagates(t *testing.T) {
	h := newHarness(5000)
	h.ex.err = errors.New("extractor: synthetic failure")

	_, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err == nil {
		t.Fatal("expected error from extractor, got nil")
	}
	if !errors.Is(err, h.ex.err) {
		t.Errorf("error chain does not contain original extractor error: %v", err)
	}
}

// TestAnalyze_EmptyExtractResult succeeds with zero counts and CountOnly=false.
func TestAnalyze_EmptyExtractResult(t *testing.T) {
	h := newHarness(5000)
	h.ex.result = domainmap.ExtractResult{}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze empty: %v", err)
	}
	if snap.EntityCount != 0 || snap.RelationCount != 0 {
		t.Errorf("expected 0/0 counts, got %d/%d", snap.EntityCount, snap.RelationCount)
	}
	if snap.CountOnly {
		t.Error("CountOnly should be false for 0 counts")
	}
}

// ---------------------------------------------------------------------------
// CD-088: New tests — UnitOfWork atomicity, ctx cancellation, FQN dedup
// ---------------------------------------------------------------------------

// TestAnalyze_UnitOfWork_AtomicRollback verifies that when UnitOfWork.Persist
// fails, Analyze returns an error and no partial snapshot is exposed.
func TestAnalyze_UnitOfWork_AtomicRollback(t *testing.T) {
	h := newHarness(5000)
	h.uow.err = errors.New("pg: connection reset")

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("pkg.A", domainmap.EntityKindFunc)},
	}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err == nil {
		t.Fatal("expected error when UnitOfWork.Persist fails, got nil")
	}
	if !errors.Is(err, h.uow.err) {
		t.Errorf("error chain must wrap UnitOfWork error: %v", err)
	}
	// Analyze must return a zero Snapshot on failure.
	if snap.ID != "" {
		t.Errorf("Snapshot.ID must be empty on failure, got %q", snap.ID)
	}
}

// TestAnalyze_ContextCancelledBeforePersist verifies that if ctx is cancelled
// after extract+dedup succeed, Analyze returns context.Canceled and does NOT
// call UnitOfWork.Persist (leaving no orphaned relational state).
func TestAnalyze_ContextCancelledBeforePersist(t *testing.T) {
	h := newHarness(5000)

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{makeEntity("pkg.A", domainmap.EntityKindFunc)},
	}

	// Pre-cancel the context. Extract+dedup don't check ctx, so they complete;
	// the ctx.Err() guard fires before Persist.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := h.svc.Analyze(ctx, defaultOpts())
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error must wrap context.Canceled, got: %v", err)
	}
	if h.uow.called {
		t.Error("UnitOfWork.Persist must NOT be called when context is cancelled before persist")
	}
}

// TestAnalyze_FQNDedup verifies that two entities with the same FQN result in
// exactly one persisted entity and snapshot.EntityCount==1 (embedding is deferred).
func TestAnalyze_FQNDedup(t *testing.T) {
	h := newHarness(5000)

	dup1 := makeEntity("pkg.A", domainmap.EntityKindFunc)
	dup2 := makeEntity("pkg.A", domainmap.EntityKindStruct) // same FQN, different kind

	h.ex.result = domainmap.ExtractResult{
		Entities: []domainmap.CodeEntity{dup1, dup2},
	}

	snap, err := h.svc.Analyze(context.Background(), defaultOpts())
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if len(h.uow.entities) != 1 {
		t.Errorf("persisted entity count: got %d, want 1", len(h.uow.entities))
	}
	if snap.EntityCount != 1 {
		t.Errorf("snapshot.EntityCount: got %d, want 1", snap.EntityCount)
	}
	// Last occurrence wins — the deduped entity should have kind Struct.
	if got := h.uow.entities[0].Kind; got != domainmap.EntityKindStruct {
		t.Errorf("deduped entity kind: got %q, want %q", got, domainmap.EntityKindStruct)
	}
}
