package filemanager

// RAGSyncer is notified after file write operations to keep the RAG index in sync.
// Implementations must be safe for concurrent use and must not block the caller.
type RAGSyncer interface {
	IndexPath(absPath string)
	DeletePath(absPath string)
}

// NoopRAGSyncer is a no-op implementation used in tests and when RAG is disabled.
type NoopRAGSyncer struct{}

func (NoopRAGSyncer) IndexPath(_ string)  {}
func (NoopRAGSyncer) DeletePath(_ string) {}
