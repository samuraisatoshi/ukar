package portability

import "errors"

// Sentinel errors for workspace export, Tipiti archive, and NFSv3 import operations.
var (
	ErrTipitiNotFound     = errors.New("portability: tipiti binary not found")
	ErrCorruptArchive     = errors.New("portability: archive verification failed")
	ErrSchemaMismatch     = errors.New("portability: bundle schema version is incompatible")
	ErrWorkspaceCollision = errors.New("portability: target workspace already exists")
	ErrDirectoryConflict  = errors.New("portability: target directory belongs to another workspace")
	ErrPathTraversal      = errors.New("portability: path escapes confined root")
	ErrMountFailed        = errors.New("portability: nfsv3 mount failed")
	ErrMountTimeout       = errors.New("portability: nfsv3 mount timed out")
	ErrInvalidProfile     = errors.New("portability: invalid compression profile")
	ErrInvalidBundle      = errors.New("portability: invalid bundle manifest")
	ErrDirtySchema        = errors.New("portability: database schema_migrations is dirty")
	ErrVaultNotEmpty      = errors.New("portability: target vault directory is not empty")
	ErrWorkspaceNotFound  = errors.New("portability: workspace not found")
	ErrImportLoadFailed   = errors.New("portability: import table load failed")
)

