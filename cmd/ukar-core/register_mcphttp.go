package main

import (
	"context"
	"net/http"
	"os"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	mcpcatalog "github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func buildMCPCatalogAndPolicy(deps coreDeps, artStore *artifact.Store) (*mcpcatalog.Catalog, *apppolicy.Service) {
	cat, err := mcpcatalog.Load()
	if err != nil {
		deps.logger.Error("mcphttp: failed to load embedded tool catalog", "err", err.Error())
		os.Exit(1)
	}
	pol := apppolicy.NewService(apppolicy.Options{
		Setting: mcphttp.ProfileFromEnv(deps.logger),
		Refs:    mcphttp.NewArtifactRefPutter(artStore),
		Warn: func(line string) {
			deps.logger.Warn(line)
		},
	})
	return cat, pol
}

func registerMCPHTTP(
	deps coreDeps,
	mux *http.ServeMux,
	cat *mcpcatalog.Catalog,
	pol *apppolicy.Service,
	canonicalizeWorkspace func(ctx context.Context, raw string) (string, bool),
) {
	var pipeline http.Handler = mux
	if canonicalizeWorkspace != nil {
		pipeline = httpapi.CanonicalizeWorkspaceHeader(canonicalizeWorkspace)(pipeline)
		pipeline = httpapi.BindRequestWorkspace(canonicalizeWorkspace)(pipeline)
	}
	srv := mcphttp.NewServer(cat, pol, pipeline)
	srv.Logger = deps.logger
	srv.Limiter = mcphttp.RateLimitFromEnv(deps.logger)
	srv.Register(mux)
}
