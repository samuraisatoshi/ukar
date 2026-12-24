package deployhttp

import (
	"context"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Retire checks the write authority of the requestor, as add-sa does, then delegates. A dry run
// needs the same authority: it lists a manifest that the requestor may not own.
func (a *authzManifestSvc) Retire(ctx context.Context, req depapp.RetireRequest) (depapp.RetireResult, error) {
	if err := a.authorizeMutation(ctx, req.Service, deploy.Env(req.Env)); err != nil {
		return depapp.RetireResult{}, err
	}
	return a.DeployManifestSvc.Retire(ctx, req)
}
