package main

import (
	"context"

	iacapp "github.com/samuraisatoshi/ukar/internal/app/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// deploy_param_registry.go — composition-root adapter for
// CD-DEPLOY-PARAM-REGISTRY-INGEST: deploy.param-ingest writes the parsed
// parameters into the iac_config registry via the existing ConfigService
// (governance fields mandatory — ingest supplies rule/owner/justification).
type paramRegistryAdapter struct {
	svc *iacapp.ConfigService
}

func (a paramRegistryAdapter) UpsertConfig(ctx context.Context, name, env, value string, secret bool, description, owner, justification string) error {
	return a.svc.Upsert(ctx, name, iac.ConfigEnv(env), value, secret, description, owner, justification)
}
