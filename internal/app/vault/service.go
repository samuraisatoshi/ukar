// Package vault is the application layer for vault document management.
// It wires domain use cases and exposes a single surface to HTTP handlers.
package vault

import (
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// VaultService aggregates all vault use cases into a single surface.
// Zero infra imports — it depends only on the domain use cases and
// the VaultRepository port.
type VaultService struct {
	readSection      *vault.ReadSectionUseCase
	writeSection     *vault.WriteSectionUseCase
	readFrontmatter  *vault.ReadFrontmatterUseCase
	writeFrontmatter *vault.WriteFrontmatterUseCase
	createDocument   *vault.CreateDocumentUseCase
	listDocuments    *vault.ListDocumentsUseCase
	search           *vault.SearchUseCase
	readTable        *vault.ReadTableUseCase
	addTableRow      *vault.AddTableRowUseCase
	updateTableRow   *vault.UpdateTableRowUseCase
	listSections     *vault.ListSectionsUseCase
	readRaw          *vault.ReadRawUseCase
	writeRaw         *vault.WriteRawUseCase
}

// NewVaultService constructs a VaultService from a VaultRepository.
func NewVaultService(repo vault.VaultRepository) *VaultService {
	return &VaultService{
		readSection:      vault.NewReadSectionUseCase(repo),
		writeSection:     vault.NewWriteSectionUseCase(repo),
		readFrontmatter:  vault.NewReadFrontmatterUseCase(repo),
		writeFrontmatter: vault.NewWriteFrontmatterUseCase(repo),
		createDocument:   vault.NewCreateDocumentUseCase(repo),
		listDocuments:    vault.NewListDocumentsUseCase(repo),
		search:           vault.NewSearchUseCase(repo),
		readTable:        vault.NewReadTableUseCase(repo),
		addTableRow:      vault.NewAddTableRowUseCase(repo),
		updateTableRow:   vault.NewUpdateTableRowUseCase(repo),
		listSections:     vault.NewListSectionsUseCase(repo),
		readRaw:          vault.NewReadRawUseCase(repo),
		writeRaw:         vault.NewWriteRawUseCase(repo),
	}
}


func (s *VaultService) ReadSection(cmd vault.ReadSectionCmd) (*vault.VaultSection, error) {
	return s.readSection.Execute(cmd)
}

func (s *VaultService) WriteSection(cmd vault.WriteSectionCmd) (*vault.VaultSection, error) {
	return s.writeSection.Execute(cmd)
}

func (s *VaultService) ReadFrontmatter(cmd vault.ReadFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	return s.readFrontmatter.Execute(cmd)
}

func (s *VaultService) WriteFrontmatter(cmd vault.WriteFrontmatterCmd) (*vault.VaultFrontmatter, error) {
	return s.writeFrontmatter.Execute(cmd)
}

func (s *VaultService) CreateDocument(cmd vault.CreateDocumentCmd) (*vault.VaultDocument, error) {
	return s.createDocument.Execute(cmd)
}

func (s *VaultService) ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return s.listDocuments.Execute(cmd)
}

func (s *VaultService) Search(cmd vault.SearchCmd) ([]vault.SearchResult, error) {
	return s.search.Execute(cmd)
}

func (s *VaultService) ReadTable(cmd vault.ReadTableCmd) (*vault.VaultTable, error) {
	return s.readTable.Execute(cmd)
}

func (s *VaultService) AddTableRow(cmd vault.AddTableRowCmd) (*vault.VaultTable, error) {
	return s.addTableRow.Execute(cmd)
}

func (s *VaultService) UpdateTableRow(cmd vault.UpdateTableRowCmd) (*vault.VaultTable, error) {
	return s.updateTableRow.Execute(cmd)
}

func (s *VaultService) ListSections(cmd vault.ListSectionsCmd) ([]vault.VaultSection, error) {
	return s.listSections.Execute(cmd)
}

func (s *VaultService) ReadRaw(cmd vault.ReadRawCmd) (string, error) {
	return s.readRaw.Execute(cmd)
}

func (s *VaultService) WriteRaw(cmd vault.WriteRawCmd) error {
	return s.writeRaw.Execute(cmd)
}

