package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	portapp "github.com/samuraisatoshi/ukar/internal/app/portability"
	portdom "github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	portabilityhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

type wsRepoPortabilityAdapter struct {
	repo *postgres.PgWorkspaceRepo
}

func (a wsRepoPortabilityAdapter) LookupWorkspace(ctx context.Context, id string) (portdom.WorkspaceMeta, error) {
	ws, err := a.repo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, workspace.ErrNotFound) {
			return portdom.WorkspaceMeta{}, fmt.Errorf("%w: %s", portdom.ErrWorkspaceNotFound, id)
		}
		return portdom.WorkspaceMeta{}, err
	}
	return portdom.WorkspaceMeta{
		ID:        ws.ID.String(),
		Name:      ws.Name,
		Directory: ws.Directory,
		GitRoot:   ws.GitRoot,
		VaultRel:  ws.VaultRel,
	}, nil
}

func registerPortability(deps coreDeps, mux *http.ServeMux) {
	arch := tipiti.NewCLIAdapter()
	store := postgres.NewPgPortabilityStore(deps.pool)
	exp := portapp.NewExporter(wsRepoPortabilityAdapter{repo: deps.wsRepo}, store, arch)
	imp := portapp.NewImporter(store, arch)
	portabilityhttp.NewHandlers(exp, imp, version).Register(mux)
}
