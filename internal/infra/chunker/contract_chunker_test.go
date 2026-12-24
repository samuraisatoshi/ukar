package chunker_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
)

const contractDoc = `---
contract_id: contracts/menu-api.md
---

## Descrição

Contrato REST da API de cardápio.

## Shape/Schema

` + "```json" + `
{"id": "string", "name": "string"}
` + "```" + `

## Exemplos

GET /menu/1 -> {"id":"1","name":"Combo"}

## Changelog resumido

- 1.0.0: versao inicial

## Dependentes conhecidos

- BACK-END
`

func TestContractChunker_SplitsPerH2Section(t *testing.T) {
	c := chunker.NewContractChunker()
	doc := rag.Document{ID: "contracts/menu-api.md", Text: contractDoc, Metadata: map[string]string{
		"contract_id": "contracts/menu-api.md", "contract_type": "rest-api",
		"owner_workspace_id": "acme-api", "status": "stable", "current_version": "1.0.0",
		"vault_path": "contracts/menu-api.md",
	}}
	chunks := c.Chunk(doc)

	if len(chunks) != 5 {
		t.Fatalf("got %d chunks, want 5 (one per H2 section)", len(chunks))
	}
	wantHeadings := []string{"Descrição", "Shape/Schema", "Exemplos", "Changelog resumido", "Dependentes conhecidos"}
	for i, want := range wantHeadings {
		if chunks[i].Metadata["section_heading"] != want {
			t.Errorf("chunk %d section_heading = %q, want %q", i, chunks[i].Metadata["section_heading"], want)
		}
	}
}

func TestContractChunker_PropagatesContractMetadataToEveryChunk(t *testing.T) {
	c := chunker.NewContractChunker()
	doc := rag.Document{ID: "contracts/menu-api.md", Text: contractDoc, Metadata: map[string]string{
		"contract_id": "contracts/menu-api.md", "contract_type": "rest-api",
		"owner_workspace_id": "acme-api", "status": "stable", "current_version": "1.0.0",
		"vault_path": "contracts/menu-api.md",
	}}
	chunks := c.Chunk(doc)

	for _, ch := range chunks {
		for _, key := range []string{"contract_id", "contract_type", "owner_workspace_id", "status", "current_version", "vault_path"} {
			if ch.Metadata[key] == "" {
				t.Errorf("chunk %q missing required metadata key %q: %+v", ch.ID, key, ch.Metadata)
			}
		}
	}
}

func TestContractChunker_ChunkIDConvention(t *testing.T) {
	c := chunker.NewContractChunker()
	doc := rag.Document{ID: "contracts/menu-api.md", Text: contractDoc}
	chunks := c.Chunk(doc)

	if chunks[0].ID != "contracts/menu-api.md#0" {
		t.Errorf("chunk[0].ID = %q, want %q", chunks[0].ID, "contracts/menu-api.md#0")
	}
	if chunks[0].DocID != "contracts/menu-api.md" {
		t.Errorf("chunk[0].DocID = %q, want doc ID", chunks[0].DocID)
	}
	if chunks[1].Index != 1 {
		t.Errorf("chunk[1].Index = %d, want 1", chunks[1].Index)
	}
}

func TestContractChunker_EmptyText_ReturnsNil(t *testing.T) {
	c := chunker.NewContractChunker()
	if got := c.Chunk(rag.Document{ID: "c1", Text: ""}); got != nil {
		t.Fatalf("got %v, want nil for empty text", got)
	}
}

func TestContractChunker_NoH2Sections_ReturnsEmpty(t *testing.T) {
	c := chunker.NewContractChunker()
	got := c.Chunk(rag.Document{ID: "c1", Text: "just plain text, no headings"})
	if len(got) != 0 {
		t.Fatalf("got %d chunks, want 0 (no H2 sections to anchor content to)", len(got))
	}
}

func TestContractChunker_DoesNotMutateSharedMetadataMap(t *testing.T) {
	sharedMeta := map[string]string{"contract_id": "c1"}
	c := chunker.NewContractChunker()
	doc := rag.Document{ID: "c1", Text: "## A\n\ntext a\n\n## B\n\ntext b", Metadata: sharedMeta}
	chunks := c.Chunk(doc)

	if len(sharedMeta) != 1 {
		t.Fatalf("caller's metadata map was mutated: %+v", sharedMeta)
	}
	if chunks[0].Metadata["section_heading"] == chunks[1].Metadata["section_heading"] {
		t.Fatal("chunks must not alias the same metadata map (siblings would clobber each other's section_heading)")
	}
}
