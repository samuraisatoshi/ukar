// Package httpapi_test — snake_case serialisation tests for CD-713.
// Verifies that domrag.Result/Chunk and domainmap.CodeEntity/Snapshot
// now emit snake_case JSON keys.
package httpapi_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ── domrag.Chunk ──────────────────────────────────────────────────────────────

func TestRagChunkCasingSnakeCase(t *testing.T) {
	c := domrag.Chunk{
		ID:             "doc-42#0",
		DocID:          "doc-42",
		Index:          0,
		Text:           "some text",
		Metadata:       map[string]string{"source": "main.go"},
		EntityFQN:      "rag.Chunk",
		Kind:           "struct",
		BoundedContext: "rag",
		Calls:          []string{"rag.Chunker"},
		CalledBy:       []string{"app.Index"},
	}
	m := mustMarshal(t, c)

	assertKey(t, m, "id")
	assertKey(t, m, "doc_id")
	assertKey(t, m, "index")
	assertKey(t, m, "text")
	assertKey(t, m, "metadata")
	assertKey(t, m, "entity_fqn")
	assertKey(t, m, "kind")
	assertKey(t, m, "bounded_context")
	assertKey(t, m, "calls")
	assertKey(t, m, "called_by")

	refuseKey(t, m, "DocID")
	refuseKey(t, m, "Index")
	refuseKey(t, m, "Text")
	refuseKey(t, m, "Metadata")
	refuseKey(t, m, "EntityFQN")
	refuseKey(t, m, "Kind")
	refuseKey(t, m, "BoundedContext")
	refuseKey(t, m, "Calls")
	refuseKey(t, m, "CalledBy")
}

// ── domrag.Result ─────────────────────────────────────────────────────────────

func TestRagResultCasingSnakeCase(t *testing.T) {
	r := domrag.Result{
		Chunk: domrag.Chunk{
			ID:             "doc-1#0",
			DocID:          "doc-1",
			Index:          0,
			Text:           "hello world",
			BoundedContext: "rag",
		},
		Score: 0.95,
	}

	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("json.Marshal(Result): %v", err)
	}
	var outer map[string]any
	if err := json.Unmarshal(b, &outer); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}

	// Top-level keys
	assertKey(t, outer, "chunk")
	assertKey(t, outer, "score")
	refuseKey(t, outer, "Chunk")
	refuseKey(t, outer, "Score")

	// Nested chunk keys
	chunkRaw, ok := outer["chunk"].(map[string]any)
	if !ok {
		t.Fatalf("expected outer.chunk to be object, got %T", outer["chunk"])
	}
	assertKey(t, chunkRaw, "id")
	assertKey(t, chunkRaw, "doc_id")
	assertKey(t, chunkRaw, "index")
	assertKey(t, chunkRaw, "text")
	assertKey(t, chunkRaw, "bounded_context")
	refuseKey(t, chunkRaw, "DocID")
	refuseKey(t, chunkRaw, "BoundedContext")
}

// ── domainmap.CodeEntity ──────────────────────────────────────────────────────

func TestCodeEntityCasingSnakeCase(t *testing.T) {
	e := domainmap.CodeEntity{
		FQN:         "github.com/samuraisatoshi/ukar/internal/domain/rag.Chunk",
		Kind:        domainmap.EntityKindStruct,
		Name:        "Chunk",
		Package:     "github.com/samuraisatoshi/ukar/internal/domain/rag",
		File:        "internal/domain/rag/rag.go",
		Line:        44,
		WorkspaceID: "ws-1",
		EmbeddingID: "emb-uuid-001",
		Metadata:    map[string]string{"visibility": "exported"},
	}
	m := mustMarshal(t, e)

	assertKey(t, m, "fqn")
	assertKey(t, m, "kind")
	assertKey(t, m, "name")
	assertKey(t, m, "package")
	assertKey(t, m, "file")
	assertKey(t, m, "line")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "embedding_id")
	assertKey(t, m, "metadata")

	refuseKey(t, m, "FQN")
	refuseKey(t, m, "Kind")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Package")
	refuseKey(t, m, "File")
	refuseKey(t, m, "Line")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "EmbeddingID")
	refuseKey(t, m, "Metadata")
}

// ── domainmap.Snapshot ────────────────────────────────────────────────────────

func TestSnapshotCasingSnakeCase(t *testing.T) {
	s := domainmap.Snapshot{
		ID:            "snap-uuid-001",
		WorkspaceID:   "ws-1",
		EntityCount:   42,
		RelationCount: 10,
		CountOnly:     false,
		CreatedAt:     time.Now(),
	}
	m := mustMarshal(t, s)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "entity_count")
	assertKey(t, m, "relation_count")
	assertKey(t, m, "count_only")
	assertKey(t, m, "created_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "EntityCount")
	refuseKey(t, m, "RelationCount")
	refuseKey(t, m, "CountOnly")
	refuseKey(t, m, "CreatedAt")
}
