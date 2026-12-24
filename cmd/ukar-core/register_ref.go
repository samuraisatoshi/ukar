package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
	"github.com/samuraisatoshi/ukar/internal/infra/artifactfs"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/workspacefs"
)

const artifactJanitorInterval = time.Hour

// openArtifactStore opens the single process-wide store and starts its hourly janitor (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
// It never returns nil: on an open failure the error is logged and every Put/Read returns it.
func openArtifactStore(ctx context.Context, logger *slog.Logger) *artifact.Store {
	store, err := newArtifactStore(logger)
	if err != nil {
		logger.Error("artifact store unavailable; ref:art put/read will fail", "err", err)
		return artifact.Unavailable(err)
	}
	go store.RunJanitor(ctx, artifactJanitorInterval, func(e error) {
		logger.Warn("artifact janitor sweep failed", "err", e)
	})
	return store
}

func newArtifactStore(logger *slog.Logger) (*artifact.Store, error) {
	dir, err := artifactDir()
	if err != nil {
		return nil, err
	}
	blobs, err := artifactfs.New(dir, logger)
	if err != nil {
		return nil, err
	}
	return artifact.NewStore(blobs, artifact.Options{Logger: logger})
}

// artifactDir reads UKAR_ARTIFACT_DIR, default $HOME/.ukar/artifacts.
func artifactDir() (string, error) {
	if dir := os.Getenv("UKAR_ARTIFACT_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("artifact store: resolve home dir: %w", err)
	}
	return filepath.Join(home, ".ukar", "artifacts"), nil
}

// buildRefRegistry builds the one ref registry (art, cardtask, card, file, oracle) over the
// shared artifact store and the shared oracle store; main calls it once.
func buildRefRegistry(deps coreDeps, store *artifact.Store) *ref.Registry {
	pool := deps.pool
	reg := ref.NewRegistry()
	reg.Register(store)
	reg.Register(ref.NewCardTaskResolver(func(ws string) ref.CardTaskGetter {
		return cardtaskinfra.NewPgCardTaskRepository(pool, ws)
	}))
	reg.Register(ref.NewCardResolver(func(ws string) ref.CardGetter {
		return postgres.NewPgCardRepo(pool, ws)
	}))
	reg.Register(ref.NewFileResolver(workspacefs.NewReader(wsapp.NewGroupRootsResolver(deps.wsRepo))))
	reg.Register(ref.NewOracleResolver(deps.oracleStore, func(m vector.Match) string {
		return ragapp.ChunkFromMatch(m).Text
	}))
	reg.Register(ref.NewSecSurfReportResolver(postgres.NewPgSecSurfReportStore(pool))) // CD-SECSURF-EVALUATOR
	return reg
}

// registerRef serves POST /tools/ref.read over the registry main built, and POST /tools/ref.put over the store.
func registerRef(deps coreDeps, mux *http.ServeMux, store *artifact.Store) {
	httpapi.NewRefReadHandlers(deps.refs, deps.workspaceID, deps.logger).Register(mux)
	httpapi.NewRefPutHandlers(store, deps.workspaceID, deps.logger).Register(mux)
}
