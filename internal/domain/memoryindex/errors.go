package memoryindex

import "errors"

// The errors that a caller tells apart. Each one wraps its context: the numbers, the folder or the cause.
var (
	// ErrRefused means that a gate refused the write: the budget, the retrieval or the allowed drop.
	ErrRefused = errors.New("memoryindex: a gate refused the write")
	// ErrConflict means that the index changed after the plan, so the write is refused.
	ErrConflict = errors.New("memoryindex: the index changed after the plan")
	// ErrNoMemory means that the workspace has no memory folder.
	ErrNoMemory = errors.New("memoryindex: no memory folder")
	// ErrModelFailed means that the embedding model failed.
	ErrModelFailed = errors.New("memoryindex: the embedding model failed")
	// ErrNotLocal means that the embedding server is not on this machine, so no text is sent.
	ErrNotLocal = errors.New("memoryindex: the embedding server is not on this machine")
	// ErrOutsideProjects means that the memory folder resolves outside the projects folder of the user.
	ErrOutsideProjects = errors.New("memoryindex: the memory folder is outside the projects folder")
)
