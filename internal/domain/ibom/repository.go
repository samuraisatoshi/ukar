package ibom

import "context"

// CodebaseScannerPort scans source code to extract external dependency references.
type CodebaseScannerPort interface {
	// Scan returns all external dependency references found in workspaceDir.
	Scan(ctx context.Context, workspaceDir string) ([]CodeDependency, error)
}

// ManifestDeclarationReaderPort reads deploy.ukar.yaml and extracts declared resources.
type ManifestDeclarationReaderPort interface {
	// Read parses the manifest in workspaceDir and returns all resource declarations.
	Read(ctx context.Context, workspaceDir string) ([]ManifestDeclaration, error)
}

// IbomRepository persists and retrieves BillOfMaterials reports.
type IbomRepository interface {
	// Save upserts a BillOfMaterials by project identifier.
	Save(ctx context.Context, bom BillOfMaterials) error
	// GetByProject returns the most recent BillOfMaterials for the given project,
	// or ErrNotFound if none exists.
	GetByProject(ctx context.Context, project string) (BillOfMaterials, error)
}

// ErrNotFound is returned when a requested IBOM record does not exist.
const ErrNotFound ibomError = "ibom: record not found"

type ibomError string

func (e ibomError) Error() string { return string(e) }
