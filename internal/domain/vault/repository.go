package vault

// ReadSectionCmd selects a section in a document by heading path.
type ReadSectionCmd struct {
	Path        string
	HeadingPath string
}

// WriteSectionCmd replaces or appends to a named section.
type WriteSectionCmd struct {
	Path    string
	Heading string
	Content string
	Mode    string // "replace" | "append"; default "replace"
}

// ReadFrontmatterCmd identifies the document to read.
type ReadFrontmatterCmd struct {
	Path string
}

// WriteFrontmatterCmd carries updates to merge into existing frontmatter.
type WriteFrontmatterCmd struct {
	Path    string
	Updates map[string]any
}

// CreateDocumentCmd carries the data needed to create a new document.
type CreateDocumentCmd struct {
	Path         string
	Frontmatter  map[string]any
	Body         string
	Template     string
	TemplateVars map[string]string
}

// ListDocumentsCmd optionally scopes the listing to a folder.
type ListDocumentsCmd struct {
	Folder string
}

// SearchCmd carries the query and optional folder scope.
type SearchCmd struct {
	Query  string
	Folder string
}

// ReadTableCmd identifies a table in a document.
type ReadTableCmd struct {
	Path       string
	Heading    string
	TableIndex int
}

// AddTableRowCmd appends a row to a table.
type AddTableRowCmd struct {
	Path       string
	Values     []string
	Heading    string
	TableIndex int
}

// UpdateTableRowCmd updates cells in a matching row by column value.
type UpdateTableRowCmd struct {
	Path        string
	MatchColumn string
	MatchValue  string
	Updates     map[string]string
	Heading     string
	TableIndex  int
}

// ListSectionsCmd identifies the document to list headings from.
type ListSectionsCmd struct {
	Path string
}

// ReadRawCmd identifies the document to read as raw text (frontmatter +
// body, verbatim, exactly as stored on disk).
type ReadRawCmd struct {
	Path string
}

// WriteRawCmd replaces a document's entire raw text (frontmatter + body,
// verbatim). Unlike WriteSection, this is a whole-file overwrite — used by
// callers (e.g. vault_compress's apply stage) that already computed the full
// resulting text themselves, line-range edit included.
type WriteRawCmd struct {
	Path    string
	Content string
}

// VaultRepository is the domain port for all vault persistence operations.
// Implementations live in internal/infra/vault.
type VaultRepository interface {
	ReadSection(cmd ReadSectionCmd) (*VaultSection, error)
	WriteSection(cmd WriteSectionCmd) (*VaultSection, error)
	ReadFrontmatter(cmd ReadFrontmatterCmd) (*VaultFrontmatter, error)
	WriteFrontmatter(cmd WriteFrontmatterCmd) (*VaultFrontmatter, error)
	CreateDocument(cmd CreateDocumentCmd) (*VaultDocument, error)
	ListDocuments(cmd ListDocumentsCmd) ([]VaultDocument, error)
	Search(cmd SearchCmd) ([]SearchResult, error)
	ReadTable(cmd ReadTableCmd) (*VaultTable, error)
	AddTableRow(cmd AddTableRowCmd) (*VaultTable, error)
	UpdateTableRow(cmd UpdateTableRowCmd) (*VaultTable, error)
	ListSections(cmd ListSectionsCmd) ([]VaultSection, error)
	ReadRaw(cmd ReadRawCmd) (string, error)
	WriteRaw(cmd WriteRawCmd) error
}

