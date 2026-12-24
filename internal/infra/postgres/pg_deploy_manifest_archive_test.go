package postgres_test

// CD-DEPLOY-MANIFEST-RETIRE: the checks of the archive adapter that need no database.
// The checks that need one are in pg_deploy_manifest_archive_integration_test.go.

import (
	"context"
	"errors"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func TestPgManifestArchive_RefusesARecordWithNoWorkspaceServiceOrEnv(t *testing.T) {
	tests := []struct {
		name string
		rec  depapp.ArchiveRecord
	}{
		{"no workspace", depapp.ArchiveRecord{Reason: "stale", Manifest: deploy.Manifest{Service: "old-api", Env: deploy.EnvDev}}},
		{"no service", depapp.ArchiveRecord{WorkspaceID: "WS-1", Reason: "stale", Manifest: deploy.Manifest{Env: deploy.EnvDev}}},
		{"no env", depapp.ArchiveRecord{WorkspaceID: "WS-1", Reason: "stale", Manifest: deploy.Manifest{Service: "old-api"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// A nil pool proves that the refusal comes before any use of the database.
			id, err := postgres.NewPgManifestArchive(nil).ArchiveManifest(context.Background(), tc.rec)
			if !errors.Is(err, postgres.ErrArchiveRecordInvalid) {
				t.Fatalf("want ErrArchiveRecordInvalid, got %v", err)
			}
			if id != "" {
				t.Fatalf("a refused record must give no id, got %q", id)
			}
		})
	}
}

func TestPgManifestArchive_NoPoolIsAnErrorNotAPanic(t *testing.T) {
	rec := depapp.ArchiveRecord{WorkspaceID: "WS-1", Reason: "stale", Manifest: deploy.Manifest{Service: "old-api", Env: deploy.EnvDev}}
	id, err := postgres.NewPgManifestArchive(nil).ArchiveManifest(context.Background(), rec)
	if err == nil || !strings.Contains(err.Error(), "no pool") {
		t.Fatalf("want an error that says there is no pool, got %v", err)
	}
	if id != "" {
		t.Fatalf("want no id, got %q", id)
	}
}
