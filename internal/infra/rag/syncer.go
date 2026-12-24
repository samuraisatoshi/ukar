package rag

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// WorkspaceLocator resolves an absolute path to the owning workspace.
// Satisfied by WorkspaceRepository (FindByDirectoryPrefix).
type WorkspaceLocator interface {
	FindByDirectoryPrefix(ctx context.Context, absPath string) (*wsdomain.Workspace, error)
}

// RAGSyncerAdapter bridges the filemanager.RAGSyncer port to the ragapp.Service.
// IndexPath reads the file, injects optional workspace metadata, and calls Service.Index.
// DeletePath logs a warning — pgvector delete is not yet supported.
type RAGSyncerAdapter struct {
	svc    *ragapp.Service
	logger *slog.Logger
	ws     WorkspaceLocator
}

// NewRAGSyncerAdapter constructs an adapter. svc and logger are required; wsLocator is optional.
func NewRAGSyncerAdapter(svc *ragapp.Service, logger *slog.Logger, wsLocator WorkspaceLocator) *RAGSyncerAdapter {
	return &RAGSyncerAdapter{svc: svc, logger: logger, ws: wsLocator}
}

// IndexPath reads absPath from disk, enriches with workspace metadata when available,
// and upserts into the RAG vector store. Errors are logged; the caller is never blocked.
func (a *RAGSyncerAdapter) IndexPath(absPath string) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		a.logger.Warn("rag syncer: cannot read file for indexing", "path", absPath, "err", err)
		return
	}
	meta := map[string]string{}
	if a.ws != nil {
		if w, err := a.ws.FindByDirectoryPrefix(context.Background(), absPath); err == nil && w != nil {
			meta["workspace_id"] = w.ID.String()
			meta["workspace_type"] = string(w.WorkspaceType)
			meta["workspace_directory"] = w.Directory
		}
	}
	doc := domrag.Document{
		ID:       stableID(absPath),
		Source:   absPath,
		Text:     string(data),
		Metadata: meta,
	}
	if err := a.svc.Index(context.Background(), doc); err != nil {
		a.logger.Warn("rag syncer: index failed", "path", absPath, "err", err)
	}
}

// DeletePath logs that removal is not yet supported by the vector store.
func (a *RAGSyncerAdapter) DeletePath(absPath string) {
	a.logger.Info("rag syncer: delete not yet supported by pgvector store — skipping", "path", absPath)
}

// stableID returns a deterministic hex ID from absPath via SHA-256.
func stableID(absPath string) string {
	h := sha256.Sum256([]byte(absPath))
	return fmt.Sprintf("%x", h[:16])
}
