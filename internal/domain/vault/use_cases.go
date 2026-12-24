package vault

import (
	"fmt"
	"strings"
)

// ErrInvalidInput is returned for input validation failures (e.g. path traversal).
// HTTP handlers should map this to 400 Bad Request.
type ErrInvalidInput struct{ Msg string }

func (e *ErrInvalidInput) Error() string { return e.Msg }

// validatePath rejects paths containing ".." to prevent directory traversal.
func validatePath(path string) error {
	if strings.Contains(path, "..") {
		return &ErrInvalidInput{Msg: "invalid path: traversal not allowed"}
	}
	return nil
}

// ReadSectionUseCase reads a named section from a vault document.
type ReadSectionUseCase struct{ repo VaultRepository }

func NewReadSectionUseCase(repo VaultRepository) *ReadSectionUseCase {
	return &ReadSectionUseCase{repo: repo}
}

func (uc *ReadSectionUseCase) Execute(cmd ReadSectionCmd) (*VaultSection, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	return uc.repo.ReadSection(cmd)
}

// WriteSectionUseCase writes or appends content to a section.
type WriteSectionUseCase struct{ repo VaultRepository }

func NewWriteSectionUseCase(repo VaultRepository) *WriteSectionUseCase {
	return &WriteSectionUseCase{repo: repo}
}

func (uc *WriteSectionUseCase) Execute(cmd WriteSectionCmd) (*VaultSection, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	if cmd.Mode == "" {
		cmd.Mode = "replace"
	}
	if cmd.Mode != "replace" && cmd.Mode != "append" {
		return nil, fmt.Errorf("invalid mode %q: must be 'replace' or 'append'", cmd.Mode)
	}
	return uc.repo.WriteSection(cmd)
}

// ReadFrontmatterUseCase reads YAML frontmatter from a document.
type ReadFrontmatterUseCase struct{ repo VaultRepository }

func NewReadFrontmatterUseCase(repo VaultRepository) *ReadFrontmatterUseCase {
	return &ReadFrontmatterUseCase{repo: repo}
}

func (uc *ReadFrontmatterUseCase) Execute(cmd ReadFrontmatterCmd) (*VaultFrontmatter, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	return uc.repo.ReadFrontmatter(cmd)
}

// WriteFrontmatterUseCase merges updates into a document's YAML frontmatter.
type WriteFrontmatterUseCase struct{ repo VaultRepository }

func NewWriteFrontmatterUseCase(repo VaultRepository) *WriteFrontmatterUseCase {
	return &WriteFrontmatterUseCase{repo: repo}
}

func (uc *WriteFrontmatterUseCase) Execute(cmd WriteFrontmatterCmd) (*VaultFrontmatter, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	if len(cmd.Updates) == 0 {
		return nil, fmt.Errorf("updates must not be empty")
	}
	return uc.repo.WriteFrontmatter(cmd)
}

// CreateDocumentUseCase creates a new markdown document.
type CreateDocumentUseCase struct{ repo VaultRepository }

func NewCreateDocumentUseCase(repo VaultRepository) *CreateDocumentUseCase {
	return &CreateDocumentUseCase{repo: repo}
}

func (uc *CreateDocumentUseCase) Execute(cmd CreateDocumentCmd) (*VaultDocument, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	if cmd.Template != "" {
		if err := validatePath(cmd.Template); err != nil {
			return nil, err
		}
	}
	return uc.repo.CreateDocument(cmd)
}

// ListDocumentsUseCase lists documents in a vault folder.
type ListDocumentsUseCase struct{ repo VaultRepository }

func NewListDocumentsUseCase(repo VaultRepository) *ListDocumentsUseCase {
	return &ListDocumentsUseCase{repo: repo}
}

func (uc *ListDocumentsUseCase) Execute(cmd ListDocumentsCmd) ([]VaultDocument, error) {
	if cmd.Folder != "" {
		if err := validatePath(cmd.Folder); err != nil {
			return nil, err
		}
	}
	return uc.repo.ListDocuments(cmd)
}

// SearchUseCase searches vault documents for text patterns.
type SearchUseCase struct{ repo VaultRepository }

func NewSearchUseCase(repo VaultRepository) *SearchUseCase {
	return &SearchUseCase{repo: repo}
}

func (uc *SearchUseCase) Execute(cmd SearchCmd) ([]SearchResult, error) {
	if cmd.Query == "" {
		return nil, fmt.Errorf("query must not be empty")
	}
	if cmd.Folder != "" {
		if err := validatePath(cmd.Folder); err != nil {
			return nil, err
		}
	}
	return uc.repo.Search(cmd)
}

// ReadTableUseCase reads a markdown table from a document.
type ReadTableUseCase struct{ repo VaultRepository }

func NewReadTableUseCase(repo VaultRepository) *ReadTableUseCase {
	return &ReadTableUseCase{repo: repo}
}

func (uc *ReadTableUseCase) Execute(cmd ReadTableCmd) (*VaultTable, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	return uc.repo.ReadTable(cmd)
}

// AddTableRowUseCase appends a row to a markdown table.
type AddTableRowUseCase struct{ repo VaultRepository }

func NewAddTableRowUseCase(repo VaultRepository) *AddTableRowUseCase {
	return &AddTableRowUseCase{repo: repo}
}

func (uc *AddTableRowUseCase) Execute(cmd AddTableRowCmd) (*VaultTable, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	if len(cmd.Values) == 0 {
		return nil, fmt.Errorf("values must not be empty")
	}
	return uc.repo.AddTableRow(cmd)
}

// UpdateTableRowUseCase updates matching cells in a markdown table row.
type UpdateTableRowUseCase struct{ repo VaultRepository }

func NewUpdateTableRowUseCase(repo VaultRepository) *UpdateTableRowUseCase {
	return &UpdateTableRowUseCase{repo: repo}
}

func (uc *UpdateTableRowUseCase) Execute(cmd UpdateTableRowCmd) (*VaultTable, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	if cmd.MatchColumn == "" {
		return nil, fmt.Errorf("match_column must not be empty")
	}
	if len(cmd.Updates) == 0 {
		return nil, fmt.Errorf("updates must not be empty")
	}
	return uc.repo.UpdateTableRow(cmd)
}

// ListSectionsUseCase lists all headings in a vault document.
type ListSectionsUseCase struct{ repo VaultRepository }

func NewListSectionsUseCase(repo VaultRepository) *ListSectionsUseCase {
	return &ListSectionsUseCase{repo: repo}
}

func (uc *ListSectionsUseCase) Execute(cmd ListSectionsCmd) ([]VaultSection, error) {
	if err := validatePath(cmd.Path); err != nil {
		return nil, err
	}
	return uc.repo.ListSections(cmd)
}

// ReadRawUseCase reads a document's full raw text (frontmatter + body,
// verbatim). Used by callers that need the exact on-disk text — e.g.
// vault_compress, whose S1 analysis line numbers must match the real file.
type ReadRawUseCase struct{ repo VaultRepository }

func NewReadRawUseCase(repo VaultRepository) *ReadRawUseCase {
	return &ReadRawUseCase{repo: repo}
}

func (uc *ReadRawUseCase) Execute(cmd ReadRawCmd) (string, error) {
	if err := validatePath(cmd.Path); err != nil {
		return "", err
	}
	return uc.repo.ReadRaw(cmd)
}

// WriteRawUseCase overwrites a document's full raw text. Used by callers
// (e.g. vault_compress's apply stage) that computed the entire resulting
// text themselves.
type WriteRawUseCase struct{ repo VaultRepository }

func NewWriteRawUseCase(repo VaultRepository) *WriteRawUseCase {
	return &WriteRawUseCase{repo: repo}
}

func (uc *WriteRawUseCase) Execute(cmd WriteRawCmd) error {
	if err := validatePath(cmd.Path); err != nil {
		return err
	}
	return uc.repo.WriteRaw(cmd)
}

