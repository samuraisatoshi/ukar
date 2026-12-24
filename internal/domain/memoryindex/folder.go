package memoryindex

import "context"

// Folder holds what a use case needs for one memory folder: the topic files, the index file, and the way to replace it.
type Folder struct {
	Source EntrySource
	Index  IndexReader
	Sink   IndexSink
}

// FolderProvider finds the memory folder of a workspace. The caller never gives a path.
// It returns ErrNoMemory when the workspace has no memory folder, and ErrOutsideProjects when the folder is not allowed.
type FolderProvider interface {
	Folder(ctx context.Context, workspaceID string) (Folder, error)
}
