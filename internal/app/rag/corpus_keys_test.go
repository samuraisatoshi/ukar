package ragapp

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// The workspace-scoped corpus search reads the chunk text and the entity id back from the stored
// metadata by these keys; this pins them to what the service writes.
func TestPack_WritesTheKeysTheCorpusSearchReads(t *testing.T) {
	if metaText != domainmap.CorpusChunkTextKey {
		t.Fatalf("the service stores chunk text under %q but the corpus search reads %q", metaText, domainmap.CorpusChunkTextKey)
	}
	meta := pack(domrag.Chunk{Text: "chunk text", Metadata: map[string]string{domainmap.CorpusEntityIDKey: "pkg.Entity"}})
	if meta[domainmap.CorpusChunkTextKey] != "chunk text" || meta[domainmap.CorpusEntityIDKey] != "pkg.Entity" {
		t.Fatalf("packed metadata = %v, want the text and the entity id under the corpus keys", meta)
	}
}
