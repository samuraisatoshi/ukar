//go:build integration

// Package ragapp_test contains end-to-end integration tests for the RAG
// application service. These tests require a running Ollama server and a
// container runtime (Podman/Docker) and are gated by the `integration` build
// tag so they never run in the default unit-test pass.
package ragapp_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// reservedKeys are the metadata keys that service.go injects and must strip
// before returning results. Defined locally because they are unexported from
// the ragapp package.
var reservedKeys = []string{"_text", "_docId", "_index"}

// TestRAGEndToEndIntegration wires the real FixedSizeChunker, OllamaEmbedder,
// and PgVectorStore through ragapp.Service and exercises the full Index →
// Search path against live infrastructure.
//
//   - Step 1: Skip when Ollama is not reachable (developer machine without GPU).
//   - Step 2: Spin up a pgvector/pgvector:pg17 container; skip if unavailable.
//   - Step 3: Run migrations, open pool, build store.
//   - Step 4: Build service with chunker.New(256,32) and ollama.NewEmbedder.
//   - Step 5: Index a three-paragraph document with distinct topics.
//   - Step 6: Search and assert semantic top-hit is the pgvector paragraph.
func TestRAGEndToEndIntegration(t *testing.T) {
	// ------------------------------------------------------------------
	// Step 1 – Ollama gate (3-second probe).
	// ------------------------------------------------------------------
	oc := ollama.NewClient()
	gateCtx, gateCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer gateCancel()

	if !oc.Available(gateCtx) {
		t.Skip("ollama unavailable — skipping RAG end-to-end integration test")
	}

	// Use a long-lived context for the rest of the test (container boot +
	// embedding calls can take tens of seconds on first pull).
	ctx := context.Background()

	// ------------------------------------------------------------------
	// Step 2 – Start pgvector container.
	// ------------------------------------------------------------------
	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg17",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("pgvector container unavailable — skipping: %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	// ------------------------------------------------------------------
	// Step 3 – Migrate + pool + store.
	// ------------------------------------------------------------------
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	defer pool.Close()

	store := postgres.NewVectorStore(pool)

	// ------------------------------------------------------------------
	// Step 4 – Build service.
	// ------------------------------------------------------------------
	embedder := ollama.NewEmbedder(oc)
	ch := chunker.New(256, 32)
	svc := ragapp.NewService(ch, embedder, store)

	// ------------------------------------------------------------------
	// Step 5 – Index a document with three semantically distinct paragraphs.
	// ------------------------------------------------------------------
	const (
		paraA = "pgvector is a Postgres extension that enables cosine similarity search over high-dimensional embedding vectors stored as column types. It supports approximate and exact nearest-neighbour search and integrates with standard SQL queries using the <=> operator."
		paraB = "Cross-compiling Go binaries for Windows and Linux is straightforward because the Go toolchain supports GOOS and GOARCH environment variables. Setting CGO_ENABLED=0 produces fully static executables with no shared-library dependencies."
		paraC = "Running Ollama models locally allows developers to generate text embeddings and completions without sending data to a remote API. The Ollama server exposes a REST interface and supports GPU acceleration on NVIDIA and Apple Silicon hardware."
	)

	doc := domrag.Document{
		ID:       "doc1",
		Text:     paraA + "\n\n" + paraB + "\n\n" + paraC,
		Metadata: map[string]string{"lang": "en"},
	}

	if err := svc.Index(ctx, doc); err != nil {
		t.Fatalf("Index: %v", err)
	}

	// ------------------------------------------------------------------
	// Step 6 – Search and assert.
	// ------------------------------------------------------------------
	res, err := svc.Search(ctx, "how does vector similarity search work in postgres?", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if len(res) < 1 {
		t.Fatalf("want at least 1 result; got 0")
	}

	top := res[0]

	// Score must be positive (some degree of similarity).
	if top.Score <= 0 {
		t.Errorf("top result Score=%v; want > 0", top.Score)
	}

	// The top result should match the pgvector paragraph (topic A).
	if !strings.Contains(top.Chunk.Text, "pgvector") {
		t.Errorf("top result text does not mention pgvector; got: %q", top.Chunk.Text)
	}

	// DocID must be preserved through the pipeline.
	if top.Chunk.DocID != "doc1" {
		t.Errorf("DocID=%q; want %q", top.Chunk.DocID, "doc1")
	}

	// Reserved keys must have been stripped.
	for _, key := range reservedKeys {
		if _, found := top.Chunk.Metadata[key]; found {
			t.Errorf("reserved key %q must not appear in Chunk.Metadata", key)
		}
	}

	// User-defined metadata must survive round-trip.
	if got := top.Chunk.Metadata["lang"]; got != "en" {
		t.Errorf("user metadata lang=%q; want %q", got, "en")
	}

	t.Logf("top result: id=%q docID=%q index=%d score=%.4f text=%.80q",
		top.Chunk.ID, top.Chunk.DocID, top.Chunk.Index, top.Score, top.Chunk.Text)
}
