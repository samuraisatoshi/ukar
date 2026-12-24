// Package chunker — contract_chunker.go
// ContractChunker splits a canonical contract document (EP-CONTRACT-GOV F1)
// into per-H2-section chunks. Unlike OracleChunker, it does not gate on a
// tool-heading slug pattern or parse markdown frontmatter: every "## " section
// becomes a chunk, and the contract's identifying metadata (contract_id,
// contract_type, owner_workspace_id, status, current_version, vault_path)
// comes from the Contract aggregate itself via doc.Metadata — not parsed from
// the markdown — because the caller (RegistrationService's indexing hook)
// already has the authoritative Contract struct in hand.
package chunker

import (
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// ContractChunker splits a contract document into one chunk per H2 section
// (matching the template's Descrição/Shape/Exemplos/Changelog/Dependentes
// sections, though it does not require any specific heading names).
type ContractChunker struct{}

// NewContractChunker returns a ready-to-use ContractChunker.
func NewContractChunker() *ContractChunker { return &ContractChunker{} }

// Compile-time assertion: ContractChunker implements rag.Chunker.
var _ rag.Chunker = (*ContractChunker)(nil)

// Chunk splits doc into one rag.Chunk per H2 ("## ") section. Returns nil
// when Text is empty. Every chunk carries doc.Metadata verbatim plus
// section_heading (the exact H2 text) — the "localização do header" the
// card asks for so a search hit can always be traced back to its section.
func (c *ContractChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}
	lines := strings.Split(doc.Text, "\n")

	type section struct {
		heading string
		lines   []string
	}
	var sections []section
	var cur *section

	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			heading := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			sections = append(sections, section{heading: heading})
			cur = &sections[len(sections)-1]
			continue
		}
		if cur != nil {
			cur.lines = append(cur.lines, line)
		}
	}

	var chunks []rag.Chunk
	for i, s := range sections {
		text := strings.TrimSpace(strings.Join(s.lines, "\n"))
		if text == "" {
			continue
		}
		meta := copyMetadata(doc.Metadata)
		if meta == nil {
			meta = make(map[string]string)
		}
		meta["section_heading"] = s.heading

		chunks = append(chunks, rag.Chunk{
			ID:       doc.ID + "#" + strconv.Itoa(i),
			DocID:    doc.ID,
			Index:    i,
			Text:     s.heading + "\n" + text,
			Metadata: meta,
		})
	}
	return chunks
}
