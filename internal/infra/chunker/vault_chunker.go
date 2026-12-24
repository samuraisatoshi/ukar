// Package chunker — vault_chunker.go
// VaultChunker classifies Obsidian vault documents by doc_class (derived from
// the top-level vault folder) and, when frontmatter is present, extracts
// card_id/epic_id so downstream retrieval (dedup/compress, doc_class filters)
// has a structural signal beyond the bare "source" path (CD-VAULT-CHUNKER-DOCCLASS).
//
// Text splitting itself is NOT reinvented here: VaultChunker strips any
// leading YAML frontmatter block and delegates the actual splitting to an
// inner rag.Chunker (WindowChunker by default, header-split for ".md"), then
// stamps doc_class/card_id/epic_id onto every resulting chunk's metadata.
package chunker

import (
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// vaultAnchor is the vault-root directory name. Paths that embed it (absolute
// filesystem paths) are trimmed to the vault-relative remainder before the
// top-level segment is inspected; vault-relative paths (the common case,
// e.g. "12-Scope-Docs/CD-XXX.md") pass through unchanged.
const vaultAnchor = "obsidian-vault"

// defaultDocClass is the fallback doc_class for any top-level folder not
// present in docClassByFolder.
const defaultDocClass = "note"

// docClassByFolder maps a lower-cased top-level vault folder to its doc_class.
// Includes both the current vault-ssot-policy taxonomy and legacy folder
// names still present in older vault trees.
var docClassByFolder = map[string]string{
	// scope-doc: current + legacy scope-doc folders, plus card folders (a card
	// is itself a scope-bearing unit for retrieval purposes).
	"scope-docs":    "scope-doc",
	"12-scope-docs": "scope-doc",
	"11-scope-docs": "scope-doc",
	"cards":         "scope-doc",
	"15-cards":      "scope-doc",
	"02-cards":      "scope-doc",

	"kb": "kb",

	"architecture":    "architecture",
	"01-architecture": "architecture",

	"deploy":    "deploy",
	"14-deploy": "deploy",

	"formal-specs":    "formal-spec",
	"13-formal-specs": "formal-spec",

	"reference":           "reference",
	"tool-reference":      "reference",
	"11-domain-reference": "reference",
}

// VaultChunker implements rag.Chunker for the vault namespace. It never
// reimplements text splitting: doc_class/card_id/epic_id classification is
// layered on top of an inner chunker's output.
type VaultChunker struct {
	inner rag.Chunker
}

// Compile-time assertion: VaultChunker implements rag.Chunker.
var _ rag.Chunker = (*VaultChunker)(nil)

// NewVaultChunker returns a VaultChunker delegating text splitting to inner.
// Pass nil to use the default WindowChunker (header-split for ".md" content,
// which covers the vault's all-Markdown corpus).
func NewVaultChunker(inner rag.Chunker) *VaultChunker {
	if inner == nil {
		inner = NewWindowChunker()
	}
	return &VaultChunker{inner: inner}
}

// Chunk splits doc via the inner chunker, then stamps every resulting chunk
// with doc_class (always present — "note" fallback) and, when derivable,
// card_id/epic_id. Returns nil when doc.Text is empty, per the Chunker
// contract.
//
// Frontmatter handling: if doc.Text starts with a "---" YAML delimiter, the
// frontmatter block is parsed for card:/epic: keys and then stripped before
// the remaining body is handed to the inner chunker — frontmatter lines never
// pollute chunk text/embeddings. Documents without a leading "---" (e.g.
// already-stripped bodies from an upstream caller) are passed through
// unchanged; card_id/epic_id then fall back to doc.Metadata, if already set
// by that caller.
func (c *VaultChunker) Chunk(doc rag.Document) []rag.Chunk {
	if doc.Text == "" {
		return nil
	}

	docClass := deriveDocClass(doc.Source, doc.Metadata)
	cardID, epicID, body := extractVaultFrontmatter(doc.Text)
	if cardID == "" {
		cardID = doc.Metadata["card_id"]
	}
	if epicID == "" {
		epicID = doc.Metadata["epic_id"]
	}

	meta := copyMetadata(doc.Metadata)
	if meta == nil {
		meta = make(map[string]string)
	}
	if meta["ext"] == "" {
		if ext := ExtForPath(doc.Source); ext != "" {
			meta["ext"] = ext
		} else {
			meta["ext"] = ".md" // vault corpus is all-Markdown
		}
	}

	innerDoc := rag.Document{
		ID:       doc.ID,
		Source:   doc.Source,
		Text:     body,
		Metadata: meta,
	}

	chunks := c.inner.Chunk(innerDoc)
	for i := range chunks {
		if chunks[i].Metadata == nil {
			chunks[i].Metadata = make(map[string]string)
		}
		chunks[i].Metadata["doc_class"] = docClass
		if cardID != "" {
			chunks[i].Metadata["card_id"] = cardID
		}
		if epicID != "" {
			chunks[i].Metadata["epic_id"] = epicID
		}
	}
	return chunks
}

// deriveDocClass classifies a document by the top-level folder of its vault-
// relative path (case-insensitive), falling back to defaultDocClass ("note")
// for any unrecognised or absent folder. source is tried first (Document.
// Source); meta["source"] is the fallback, matching how the vault-index
// pipeline populates both fields.
func deriveDocClass(source string, meta map[string]string) string {
	path := source
	if path == "" && meta != nil {
		path = meta["source"]
	}
	if path == "" {
		return defaultDocClass
	}

	path = strings.ReplaceAll(path, "\\", "/")
	if idx := strings.LastIndex(strings.ToLower(path), vaultAnchor+"/"); idx >= 0 {
		path = path[idx+len(vaultAnchor)+1:]
	}
	path = strings.TrimPrefix(path, "/")

	segs := strings.SplitN(path, "/", 2)
	if len(segs) < 2 {
		// No folder segment (file sits at vault root) — nothing to classify by.
		return defaultDocClass
	}

	first := strings.ToLower(strings.TrimSpace(segs[0]))
	if class, ok := docClassByFolder[first]; ok {
		return class
	}
	return defaultDocClass
}

// extractVaultFrontmatter parses a leading "---"-delimited YAML frontmatter
// block for the "card" and "epic" keys (simple scalar values only — no lists,
// no nested maps; matches the vault's scope-doc frontmatter convention). It
// returns the derived card_id/epic_id plus the body text with the
// frontmatter block (and surrounding blank lines) removed.
//
// Text without a leading "---" line is returned unchanged with empty
// card_id/epic_id — the caller falls back to doc.Metadata in that case.
func extractVaultFrontmatter(text string) (cardID, epicID, body string) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", text
	}

	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
		trimmed := strings.TrimSpace(lines[i])
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := strings.Trim(strings.TrimSpace(trimmed[idx+1:]), `"'`)
		switch key {
		case "card":
			cardID = val
		case "epic":
			epicID = val
		}
	}

	if end == -1 {
		// Unterminated frontmatter block — defensive fallback: treat the whole
		// text as body rather than silently dropping content.
		return cardID, epicID, text
	}

	rest := strings.Join(lines[end+1:], "\n")
	return cardID, epicID, strings.TrimSpace(rest)
}
