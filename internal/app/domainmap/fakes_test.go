package dmapp_test

// fakes_test.go — shared test doubles + helpers for the dmapp_test package
// (service_test.go, query_service_test.go). Split out of service_test.go
// (LOC guardrail — code review flagged it approaching the 550-line ceiling).

import (
	"context"
	"errors"
	"sync"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// fixedClock is a deterministic domainmap.Clock for tests.
type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

// fakeExtractor returns a preset ExtractResult, ignoring opts.
type fakeExtractor struct {
	result domainmap.ExtractResult
	err    error
}

func (f *fakeExtractor) Extract(_ context.Context, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return f.result, f.err
}

// fakeUnitOfWork records the Persist call; thread-safe.
type fakeUnitOfWork struct {
	mu        sync.Mutex
	entities  []domainmap.CodeEntity
	relations []domainmap.Relation
	snap      domainmap.Snapshot
	scope     domainmap.ScopeState
	called    bool
	err       error
}

func (f *fakeUnitOfWork) Persist(_ context.Context, entities []domainmap.CodeEntity, relations []domainmap.Relation, snap domainmap.Snapshot, scope domainmap.ScopeState) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = true
	f.entities = entities
	f.relations = relations
	f.snap = snap
	f.scope = scope
	return nil
}

// fakeEmbedder returns a deterministic 3-dim vector; fails when text == failText.
type fakeEmbedder struct {
	failText string
}

var _ inference.Embedder = (*fakeEmbedder)(nil)

func (e *fakeEmbedder) Dimensions() int { return 3 }
func (e *fakeEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, err := e.Embed(ctx, t)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (e *fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	if e.failText != "" && text == e.failText {
		return nil, errors.New("fakeEmbedder: forced failure")
	}
	return []float32{1.0, 0.5, float32(len(text))}, nil
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func makeEntity(fqn string, kind domainmap.EntityKind) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, kind, fqn, "pkg", "f.go", 1, "", "", nil)
	if err != nil {
		panic(err)
	}
	return e
}

func makeRelation(from, to string, kind domainmap.RelationKind) domainmap.Relation {
	return domainmap.Relation{From: from, To: to, Kind: kind, Confidence: 1.0}
}

type harness struct {
	ex  *fakeExtractor
	uow *fakeUnitOfWork
	svc *dmapp.AnalyzeService
}

func newHarness(snapshotLimit int) *harness {
	h := &harness{
		ex:  &fakeExtractor{},
		uow: &fakeUnitOfWork{},
	}
	h.svc = dmapp.NewAnalyzeService(
		h.ex, h.uow,
		dmapp.Config{SnapshotLimit: snapshotLimit},
	)
	return h
}

func defaultOpts() domainmap.ExtractOptions {
	return domainmap.ExtractOptions{
		Mode:        domainmap.ExtractModeSyntax,
		Root:        "/src",
		WorkspaceID: "ws-test",
	}
}
