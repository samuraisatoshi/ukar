package dmapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ── stubs ──────────────────────────────────────────────────────────────────────

type stubEntityReader struct{ entities []domainmap.CodeEntity }

func (r *stubEntityReader) Get(_ context.Context, fqn, ws string) (domainmap.CodeEntity, error) {
	return domainmap.CodeEntity{}, domainmap.ErrNotFound
}
func (r *stubEntityReader) List(_ context.Context, _ string) ([]domainmap.CodeEntity, error) {
	return r.entities, nil
}
func (r *stubEntityReader) ListByFile(_ context.Context, _, file string) ([]domainmap.CodeEntity, error) {
	out := make([]domainmap.CodeEntity, 0, len(r.entities))
	for _, e := range r.entities {
		if e.File == file {
			out = append(out, e)
		}
	}
	return out, nil
}

type stubRelationReader struct{ relations []domainmap.Relation }

func (r *stubRelationReader) Get(_ context.Context, from, to string, kind domainmap.RelationKind) (domainmap.Relation, error) {
	return domainmap.Relation{}, domainmap.ErrNotFound
}
func (r *stubRelationReader) List(_ context.Context, _ string) ([]domainmap.Relation, error) {
	return r.relations, nil
}

type stubRAGPort struct {
	calls      []string
	batchSizes []int
	err        error
}

func (p *stubRAGPort) IndexDoc(_ context.Context, id, _ string, _ map[string]string) error {
	p.calls = append(p.calls, id)
	return p.err
}

func (p *stubRAGPort) IndexDocsBatch(_ context.Context, docs []domainmap.RAGIndexDoc) error {
	p.batchSizes = append(p.batchSizes, len(docs))
	for _, d := range docs {
		p.calls = append(p.calls, d.ID)
	}
	return p.err
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

// ── tests ──────────────────────────────────────────────────────────────────────

func TestRAGIndexService_IndexAll_Happy(t *testing.T) {
	entities := []domainmap.CodeEntity{
		{FQN: "pkg.Foo", Name: "Foo", Kind: "func", File: "foo.go", Line: 1, WorkspaceID: "ws-1"},
		{FQN: "pkg.Bar", Name: "Bar", Kind: "struct", File: "bar.go", Line: 10, WorkspaceID: "ws-1"},
	}
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{entities: entities}, &stubRelationReader{}, port, fixedClock{t: time.Now()})

	count, err := svc.IndexAll(context.Background(), "ws-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 indexed, got %d", count)
	}
	if len(port.calls) != 2 {
		t.Fatalf("expected 2 IndexDoc calls, got %d", len(port.calls))
	}
}

func TestRAGIndexService_IndexAll_EmptyWorkspace(t *testing.T) {
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{}, &stubRelationReader{}, port, fixedClock{t: time.Now()})

	count, err := svc.IndexAll(context.Background(), "ws-empty", false)
	if err != nil {
		t.Fatalf("empty workspace should return (0, nil), got err=%v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0, got %d", count)
	}
}

func TestRAGIndexService_IndexAll_RateLimit(t *testing.T) {
	base := time.Now()
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{}, &stubRelationReader{}, port, fixedClock{t: base})

	// First call: OK
	if _, err := svc.IndexAll(context.Background(), "ws-rl", false); err != nil {
		t.Fatalf("first call should succeed: %v", err)
	}

	// Second call within 1h: rate limited
	svc2 := &RAGIndexService{
		reader:    &stubEntityReader{},
		relReader: &stubRelationReader{},
		ragPort:   port,
		clock:     fixedClock{t: base.Add(30 * time.Minute)},
		lastRun:   svc.lastRun,
	}
	_, err := svc2.IndexAll(context.Background(), "ws-rl", false)
	if !errors.Is(err, domainmap.ErrReindexRateLimited) {
		t.Fatalf("expected ErrReindexRateLimited, got %v", err)
	}
}

// TestRAGIndexService_IndexAll_ForceBypassesRateLimit verifies force=true
// allows a re-run inside the 1-hour cooldown window (CD-RAG-INDEX-FORCE-BYPASS-COOLDOWN).
func TestRAGIndexService_IndexAll_ForceBypassesRateLimit(t *testing.T) {
	base := time.Now()
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{}, &stubRelationReader{}, port, fixedClock{t: base})

	if _, err := svc.IndexAll(context.Background(), "ws-force", false); err != nil {
		t.Fatalf("first call should succeed: %v", err)
	}

	// Second call within 1h but force=true: must succeed, not rate-limited.
	svc2 := &RAGIndexService{
		reader:    &stubEntityReader{},
		relReader: &stubRelationReader{},
		ragPort:   port,
		clock:     fixedClock{t: base.Add(30 * time.Minute)},
		lastRun:   svc.lastRun,
	}
	if _, err := svc2.IndexAll(context.Background(), "ws-force", true); err != nil {
		t.Fatalf("force=true should bypass the cooldown, got: %v", err)
	}
}

func TestRAGIndexService_IndexAll_RateLimit_AfterCooldown(t *testing.T) {
	base := time.Now()
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{}, &stubRelationReader{}, port, fixedClock{t: base})
	svc.IndexAll(context.Background(), "ws-cd", false) //nolint:errcheck

	// After 1h cooldown: allowed
	svc2 := &RAGIndexService{
		reader:    &stubEntityReader{},
		relReader: &stubRelationReader{},
		ragPort:   port,
		clock:     fixedClock{t: base.Add(61 * time.Minute)},
		lastRun:   svc.lastRun,
	}
	if _, err := svc2.IndexAll(context.Background(), "ws-cd", false); err != nil {
		t.Fatalf("expected success after cooldown, got %v", err)
	}
}

func TestRAGIndexService_IndexAll_Tags(t *testing.T) {
	entities := []domainmap.CodeEntity{
		{FQN: "pkg.X", Name: "X", Kind: "func", File: "x.go", Line: 5, WorkspaceID: "ws-tags"},
	}
	var capturedTags map[string]string
	port := &captureRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{entities: entities}, &stubRelationReader{}, port, fixedClock{t: time.Now()})
	svc.IndexAll(context.Background(), "ws-tags", false) //nolint:errcheck
	capturedTags = port.tags

	if capturedTags["domain_map"] != "true" {
		t.Errorf("expected tag domain_map=true, got %q", capturedTags["domain_map"])
	}
	if capturedTags["entity_id"] != "pkg.X" {
		t.Errorf("expected tag entity_id=pkg.X, got %q", capturedTags["entity_id"])
	}
	if capturedTags["entity_fqn"] != "pkg.X" {
		t.Errorf("expected tag entity_fqn=pkg.X, got %q", capturedTags["entity_fqn"])
	}
	if capturedTags["workspace_id"] != "ws-tags" {
		t.Errorf("expected tag workspace_id=ws-tags, got %q", capturedTags["workspace_id"])
	}
}

// TestRAGIndexService_IndexAll_Batches300 verifies that 300 entities are
// grouped into batches of ragIndexBatchSize (128/128/44) instead of one
// IndexDocsBatch call per entity (CD-RAG-INDEX-BATCH-TIMEOUT-FIX).
func TestRAGIndexService_IndexAll_Batches300(t *testing.T) {
	const n = 300
	entities := make([]domainmap.CodeEntity, n)
	for i := range entities {
		entities[i] = domainmap.CodeEntity{FQN: "pkg.E", WorkspaceID: "ws-300"}
	}
	port := &stubRAGPort{}
	svc := NewRAGIndexService(&stubEntityReader{entities: entities}, &stubRelationReader{}, port, fixedClock{t: time.Now()})

	count, err := svc.IndexAll(context.Background(), "ws-300", false)
	if err != nil {
		t.Fatal(err)
	}
	if count != n {
		t.Fatalf("expected %d indexed, got %d", n, count)
	}
	wantBatches := []int{128, 128, 44}
	if len(port.batchSizes) != len(wantBatches) {
		t.Fatalf("expected %d IndexDocsBatch calls, got %d (%v)", len(wantBatches), len(port.batchSizes), port.batchSizes)
	}
	for i, want := range wantBatches {
		if port.batchSizes[i] != want {
			t.Errorf("batch %d: expected size %d, got %d", i, want, port.batchSizes[i])
		}
	}
}

type captureRAGPort struct{ tags map[string]string }

func (p *captureRAGPort) IndexDoc(_ context.Context, _, _ string, tags map[string]string) error {
	p.tags = tags
	return nil
}

func (p *captureRAGPort) IndexDocsBatch(_ context.Context, docs []domainmap.RAGIndexDoc) error {
	if len(docs) > 0 {
		p.tags = docs[0].Tags
	}
	return nil
}
