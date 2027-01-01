package dmapp

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeRichCtxProvider struct {
	data map[string]domainmap.RichEntityContext
}

func (f fakeRichCtxProvider) EnrichEntities(_ context.Context, _ string, _ []domainmap.CodeEntity) (map[string]domainmap.RichEntityContext, error) {
	return f.data, nil
}

type fakeHashPendingStore struct {
	fakePendingStore
	hashes map[string]string
	rows   map[string]domainmap.CodeEntity
}

func (f *fakeHashPendingStore) SetEmbeddingWithHash(_ context.Context, workspaceID, fqn, embID, embedHash string) error {
	if err := f.SetEmbeddingID(context.Background(), workspaceID, fqn, embID); err != nil {
		return err
	}
	if f.hashes == nil {
		f.hashes = map[string]string{}
	}
	key := workspaceID + "|" + fqn
	f.hashes[key] = embedHash
	if f.rows != nil {
		if row, ok := f.rows[key]; ok {
			row.EmbeddingID = embID
			row.EmbedHash = embedHash
			f.rows[key] = row
		}
	}
	return nil
}

func TestEmbeddingWorker_RichCardAndHashSkip(t *testing.T) {
	unchangedEnt := domainmap.CodeEntity{
		WorkspaceID: "WS-A", FQN: "pkg.Same", Kind: domainmap.EntityKindFunc, Name: "Same", File: "a.go", Line: 1,
		EmbeddingID: "existing-id",
		ContentHash: "code-hash-same",
	}
	sameDoc := domainmap.BuildRichEntityDoc(unchangedEnt, domainmap.RichEntityContext{RuleIDs: []string{"BR-SAME"}})
	unchangedEnt.EmbedHash = sameDoc.ContentHash

	changedEnt := domainmap.CodeEntity{
		WorkspaceID: "WS-A", FQN: "pkg.Changed", Kind: domainmap.EntityKindFunc, Name: "Changed", File: "b.go", Line: 5,
		ContentHash: "code-hash-changed",
	}

	store := &fakeHashPendingStore{
		fakePendingStore: fakePendingStore{pending: []domainmap.CodeEntity{unchangedEnt, changedEnt}},
		rows: map[string]domainmap.CodeEntity{
			"WS-A|pkg.Same":    unchangedEnt,
			"WS-A|pkg.Changed": changedEnt,
		},
	}
	vs := &wkVectorStore{}
	w := NewEmbeddingWorker(store, wkEmbedder{}, vs).WithContextProvider(fakeRichCtxProvider{
		data: map[string]domainmap.RichEntityContext{
			"pkg.Same":    {RuleIDs: []string{"BR-SAME"}},
			"pkg.Changed": {Capabilities: []string{"CAP-X"}, RuleIDs: []string{"BR-01"}, ProblemIDs: []string{"PRB-1"}, SecurityRoles: []string{"db_access"}},
		},
	})

	n, err := w.drainOnce(context.Background())
	if err != nil {
		t.Fatalf("drainOnce: %v", err)
	}
	if n != 1 || len(vs.upserts) != 1 {
		t.Fatalf("want 1 re-embedded entity, got n=%d upserts=%d", n, len(vs.upserts))
	}
	meta := vs.upserts[0].Metadata
	if meta["capability"] != "CAP-X" || meta["rule_ids"] != "BR-01" || meta["problem_ids"] != "PRB-1" {
		t.Fatalf("missing ontology tags in metadata: %+v", meta)
	}
	if !strings.Contains(meta["_text"], "BR-01") || len(meta["content_hash"]) != 64 {
		t.Fatalf("expected rich _text and 64-char content_hash, got %+v", meta)
	}
	if got := store.hashes["WS-A|pkg.Changed"]; got != meta["content_hash"] {
		t.Fatalf("persisted embed hash = %q, want %q", got, meta["content_hash"])
	}
	// Verify SetEmbeddingWithHash updates EmbedHash without mutating ContentHash.
	sameRow := store.rows["WS-A|pkg.Same"]
	changedRow := store.rows["WS-A|pkg.Changed"]
	if sameRow.ContentHash != "code-hash-same" || changedRow.ContentHash != "code-hash-changed" {
		t.Fatalf("code ContentHash mutated: %q, %q", sameRow.ContentHash, changedRow.ContentHash)
	}
	if changedRow.EmbedHash != meta["content_hash"] {
		t.Fatalf("changedRow.EmbedHash = %q, want %q", changedRow.EmbedHash, meta["content_hash"])
	}
}

type fakeOntoDocSource struct{ nodes []OntologyRAGNode }

func (f fakeOntoDocSource) ListOntologyDocs(_ context.Context, _ string) ([]OntologyRAGNode, error) {
	return f.nodes, nil
}

type captureOntoRAGPort struct{ docs []domainmap.RAGIndexDoc }

func (c *captureOntoRAGPort) IndexDoc(_ context.Context, id, content string, tags map[string]string) error {
	c.docs = append(c.docs, domainmap.RAGIndexDoc{ID: id, Content: content, Tags: tags})
	return nil
}

func (c *captureOntoRAGPort) IndexDocsBatch(_ context.Context, docs []domainmap.RAGIndexDoc) error {
	c.docs = append(c.docs, docs...)
	return nil
}

func TestOntologyRAGIndexer_TargetedAndFull(t *testing.T) {
	src := fakeOntoDocSource{nodes: []OntologyRAGNode{
		{ID: "BR-2", Kind: "business_rule", Title: "Rule Two", Status: "verified", Criticality: "high", Capability: "CAP-A", RuleIDs: []string{"BR-2"}},
		{ID: "BR-1", Kind: "business_rule", Title: "Rule One", Status: "planned", Criticality: "medium", ProblemIDs: []string{"PRB-1"}},
	}}
	port := &captureOntoRAGPort{}
	idx := NewOntologyRAGIndexer(src, port)

	n, err := idx.IndexNodes(context.Background(), "WS-1", []string{"BR-1"})
	if err != nil || n != 1 || len(port.docs) != 1 || port.docs[0].ID != "onto:BR-1" {
		t.Fatalf("targeted index: n=%d err=%v docs=%+v", n, err, port.docs)
	}
	if port.docs[0].Tags["problem_ids"] != "PRB-1" || port.docs[0].Tags["onto_node_id"] != "BR-1" {
		t.Fatalf("unexpected tags: %+v", port.docs[0].Tags)
	}

	port.docs = nil
	n, err = idx.IndexNodes(context.Background(), "WS-1", nil)
	if err != nil || n != 2 || port.docs[0].ID != "onto:BR-1" || port.docs[1].ID != "onto:BR-2" {
		t.Fatalf("full index: n=%d err=%v docs=%+v", n, err, port.docs)
	}
}
