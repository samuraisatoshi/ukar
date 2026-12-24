package icgapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ImportFromState is the W0 discovery entrypoint (EP-112): it reads a
// structured infrastructure source (Terraform state or GCP Cloud Asset
// Inventory), maps resources to ICG entities and reconciles them into the
// graph. dryRun computes the new/updated/unchanged diff without persisting;
// a real run upserts idempotently via RegisterEntity, auto-registering any
// entity type the discovered resources reference but that isn't declared yet.
func (s *Service) ImportFromState(ctx context.Context, workspaceID, source, path, env string, dryRun bool) (ImportResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return ImportResult{}, err
	}
	if env == "" {
		return ImportResult{}, fmt.Errorf("icg.import: env is required")
	}
	if path == "" {
		return ImportResult{}, fmt.Errorf("icg.import: path is required")
	}

	var parser StateParser
	switch ImportSource(source) {
	case SourceTerraform:
		parser = TerraformParser{}
	case SourceCAI:
		parser = CAIParser{}
	default:
		return ImportResult{}, fmt.Errorf("icg.import: unknown source %q (want terraform|cai)", source)
	}

	data, err := readImportSource(ctx, path)
	if err != nil {
		return ImportResult{}, err
	}

	parsed, skipped, err := parser.Parse(data, env)
	if err != nil {
		return ImportResult{}, err
	}

	// Diff + idempotent upsert are handled by the shared reconciler (CD-1104).
	return s.reconcileEntities(ctx, workspaceID, env, source, parsed, skipped, dryRun)
}

// ensureEntityTypes registers, idempotently, any type_id referenced by the
// discovered entities that is not yet declared. Discovery must not fail merely
// because a real resource kind hasn't been hand-registered.
func (s *Service) ensureEntityTypes(ctx context.Context, entities []icg.Entity) error {
	seen := map[string]struct{}{}
	for _, e := range entities {
		if _, done := seen[e.TypeID]; done {
			continue
		}
		seen[e.TypeID] = struct{}{}
		_, err := s.store.GetEntityType(ctx, e.TypeID)
		if err == nil {
			continue
		}
		if !errors.Is(err, icg.ErrTypeNotFound) {
			return fmt.Errorf("icg.import: check type %q: %w", e.TypeID, err)
		}
		t := icg.EntityType{ID: e.TypeID, Label: e.TypeID, CreatedAt: time.Now()}
		if err := s.store.UpsertEntityType(ctx, t); err != nil {
			return fmt.Errorf("icg.import: auto-register type %q: %w", e.TypeID, err)
		}
	}
	return nil
}

// readImportSource loads the raw bytes of a local file or a gs:// object. GCS
// URIs are fetched via `gsutil cp` to a temp file, reusing the same read-only
// gcloud tooling the drift service relies on.
func readImportSource(ctx context.Context, path string) ([]byte, error) {
	if strings.HasPrefix(path, "gs://") {
		tmp, err := os.CreateTemp("", "icg-import-*.tmp")
		if err != nil {
			return nil, fmt.Errorf("icg.import: create temp: %w", err)
		}
		tmpName := tmp.Name()
		_ = tmp.Close()
		defer func() { _ = os.Remove(tmpName) }()

		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		if out, err := runCmd(cctx, ".", "gsutil", "cp", path, tmpName); err != nil {
			return nil, fmt.Errorf("icg.import: gsutil cp %s: %w (%s)", path, err, strings.TrimSpace(out))
		}
		return os.ReadFile(tmpName)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("icg.import: read %s: %w", path, err)
	}
	return b, nil
}
