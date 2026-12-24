package kbinfra

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
)

// VaultRootResolver resolves a workspace's registered root directory and
// optional relative vault folder.
type VaultRootResolver interface {
	VaultRootForWorkspace(ctx context.Context, workspaceID string) (root, vaultRel string, ok bool)
}

// DocReaderOpener constructs a DocTextReader rooted at an absolute vault directory.
// Injected from the composition root so infra/kanban never imports infra/vault.
type DocReaderOpener func(vaultDir string) (kbapp.DocTextReader, error)

// WorkspaceDocTextReader implements kbapp.DocTextReader by resolving the
// request workspace's own vault directory per call. When workspaceID is
// non-empty and a resolver is wired, failures fail closed and never fall back
// to another workspace's boot-time vault.
type WorkspaceDocTextReader struct {
	resolver    VaultRootResolver
	open        DocReaderOpener
	workspaceID string
	fallback    kbapp.DocTextReader
}

// NewWorkspaceDocTextReader constructs a workspace-scoped DocTextReader.
func NewWorkspaceDocTextReader(resolver VaultRootResolver, open DocReaderOpener, workspaceID string, fallback kbapp.DocTextReader) *WorkspaceDocTextReader {
	return &WorkspaceDocTextReader{
		resolver:    resolver,
		open:        open,
		workspaceID: strings.TrimSpace(workspaceID),
		fallback:    fallback,
	}
}

// ReadDocText reads ref from the resolved workspace vault, failing closed when
// a non-empty workspaceID cannot be resolved or carries an unsafe vaultRel.
func (r *WorkspaceDocTextReader) ReadDocText(ctx context.Context, ref string) (string, bool, error) {
	if r.workspaceID != "" && r.resolver != nil {
		root, vaultRel, ok := r.resolver.VaultRootForWorkspace(ctx, r.workspaceID)
		if !ok || strings.TrimSpace(root) == "" {
			return "", false, fmt.Errorf("workspace %q: vault root is not resolvable", r.workspaceID)
		}
		safeRel, err := validateVaultRel(vaultRel)
		if err != nil {
			return "", false, fmt.Errorf("workspace %q: invalid vault_rel %q: %w", r.workspaceID, vaultRel, err)
		}
		if r.open == nil {
			return "", false, fmt.Errorf("workspace %q: vault doc opener is not configured", r.workspaceID)
		}
		reader, err := r.open(filepath.Join(root, safeRel))
		if err != nil {
			return "", false, fmt.Errorf("workspace %q: failed to open vault at %q: %w", r.workspaceID, safeRel, err)
		}
		return reader.ReadDocText(ctx, ref)
	}
	if r.fallback != nil {
		return r.fallback.ReadDocText(ctx, ref)
	}
	return "", false, fmt.Errorf("vault doc reader is not configured")
}

func validateVaultRel(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "obsidian-vault", nil
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", fmt.Errorf("absolute path is not allowed")
	}
	for _, seg := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", fmt.Errorf("parent directory traversal is not allowed")
		}
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("vault_rel escapes workspace root")
	}
	return cleaned, nil
}
