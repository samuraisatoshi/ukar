package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
)

type pgOntologyEdgeEvidenceAdapter struct {
	pool   *pgxpool.Pool
	wsRepo workspaceRootReader
}

func newPgOntologyEdgeEvidenceAdapter(pool *pgxpool.Pool, wsRepo workspaceRootReader) *pgOntologyEdgeEvidenceAdapter {
	return &pgOntologyEdgeEvidenceAdapter{pool: pool, wsRepo: wsRepo}
}

func (a *pgOntologyEdgeEvidenceAdapter) LookupCodeEntities(
	ctx context.Context, workspaceID string, fqns []string,
) (map[string]ontoapp.CodeEntityEvidence, error) {
	out := make(map[string]ontoapp.CodeEntityEvidence, len(fqns))
	if a.pool == nil || len(fqns) == 0 {
		return out, nil
	}
	rows, err := a.pool.Query(ctx, `
		SELECT fqn, content_hash, COALESCE(file, ''), COALESCE(line, 0)
		FROM dm_entities
		WHERE workspace_id = $1 AND fqn = ANY($2)
	`, workspaceID, fqns)
	if err != nil {
		return nil, fmt.Errorf("ontology edge evidence: lookup dm_entities: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ev ontoapp.CodeEntityEvidence
		if err := rows.Scan(&ev.FQN, &ev.ContentHash, &ev.File, &ev.Line); err != nil {
			return nil, fmt.Errorf("ontology edge evidence: scan dm_entities: %w", err)
		}
		out[ev.FQN] = ev
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ontology edge evidence: iterate dm_entities: %w", err)
	}

	roleRows, err := a.pool.Query(ctx, `
		SELECT fqn, role
		FROM dm_entity_roles
		WHERE workspace_id = $1 AND fqn = ANY($2)
	`, workspaceID, fqns)
	if err != nil {
		return nil, fmt.Errorf("ontology edge evidence: lookup dm_entity_roles: %w", err)
	}
	defer roleRows.Close()
	for roleRows.Next() {
		var fqn, role string
		if err := roleRows.Scan(&fqn, &role); err != nil {
			return nil, fmt.Errorf("ontology edge evidence: scan dm_entity_roles: %w", err)
		}
		if ev, ok := out[fqn]; ok {
			ev.Roles = append(ev.Roles, role)
			out[fqn] = ev
		}
	}
	if err := roleRows.Err(); err != nil {
		return nil, fmt.Errorf("ontology edge evidence: iterate dm_entity_roles: %w", err)
	}
	return out, nil
}

func (a *pgOntologyEdgeEvidenceAdapter) HashWorkspaceFile(
	ctx context.Context, workspaceID, relPath string,
) (string, bool, error) {
	if a.wsRepo == nil {
		return "", false, errors.New("workspace repository not configured")
	}
	cleanRel := strings.TrimSpace(relPath)
	if cleanRel == "" || filepath.IsAbs(cleanRel) {
		return "", false, fmt.Errorf("invalid relative file path: %q", relPath)
	}
	cleanRel = filepath.Clean(cleanRel)
	if cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", false, fmt.Errorf("path escapes workspace root: %q", relPath)
	}
	ws, err := a.wsRepo.FindByID(ctx, workspaceID)
	if err != nil || ws == nil {
		return "", false, fmt.Errorf("workspace %q root unavailable", workspaceID)
	}
	baseRoot := strings.TrimSpace(ws.GitRoot)
	if baseRoot == "" {
		baseRoot = strings.TrimSpace(ws.Directory)
	}
	if baseRoot == "" {
		return "", false, fmt.Errorf("workspace %q root unavailable", workspaceID)
	}
	rootReal, err := filepath.EvalSymlinks(filepath.Clean(baseRoot))
	if err != nil {
		return "", false, fmt.Errorf("resolve workspace root: %w", err)
	}
	target := filepath.Join(rootReal, cleanRel)
	targetReal, err := filepath.EvalSymlinks(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("resolve target file: %w", err)
	}
	if !strings.HasPrefix(targetReal, rootReal+string(filepath.Separator)) {
		return "", false, fmt.Errorf("symlink escapes workspace root: %q", relPath)
	}
	raw, err := os.ReadFile(targetReal)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read target file: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true, nil
}
