package deployhttp

import (
	"context"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ChangeServiceAccount checks the write authority of the requestor, as add-sa
// does, then delegates. A dry run needs the same authority: it shows the old
// account list, so it is a read of a manifest that the requestor may not own.
func (a *authzManifestSvc) ChangeServiceAccount(ctx context.Context, service string, env deploy.Env, op depapp.AccountOp, sa string, dryRun bool) (depapp.AccountResult, error) {
	if err := a.authorizeMutation(ctx, service, env); err != nil {
		return depapp.AccountResult{}, err
	}
	return a.DeployManifestSvc.ChangeServiceAccount(ctx, service, env, op, sa, dryRun)
}
