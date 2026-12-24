// Package vault defines the vault bounded context — markdown document CRUD.
// Zero infrastructure imports; all persistence is through VaultRepository.
package vault

import "errors"

// ErrNotFound is returned when a document or section does not exist.
var ErrNotFound = errors.New("vault: not found")

// VaultSection is a heading + content block from a markdown document.
type VaultSection struct {
	Heading string
	Level   int
	Content string
}

// VaultFrontmatter holds the parsed YAML metadata at the top of a document.
type VaultFrontmatter struct {
	Path string
	Data map[string]any
}

// VaultDocument is a summary view of a vault markdown file.
type VaultDocument struct {
	Path    string
	Title   string
	Tags    []string
	Created string
}

// VaultTable is a parsed markdown table.
type VaultTable struct {
	Headers    []string
	Alignments []string // "left" | "center" | "right"
	Rows       [][]string
}

// SearchResult is a single match from a text search across vault documents.
type SearchResult struct {
	Path  string
	Line  int
	Match string
}

// FolderStat holds per-folder document statistics.
type FolderStat struct {
	Name     string `json:"name"`
	DocCount int    `json:"doc_count"`
}

// VaultInspectResult is the output of vault-inspect.
type VaultInspectResult struct {
	Folders   []FolderStat `json:"folders"`
	TotalDocs int          `json:"total_docs"`
}
