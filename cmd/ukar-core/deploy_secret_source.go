package main

import (
	"context"

	iacapp "github.com/samuraisatoshi/ukar/internal/app/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
)

// deploy_secret_source.go — composition-root adapter for
// CD-DEPLOY-PASS-SECRETS-VAULT: as declarações de fonte de secret vivem no
// mesmo registry iac_config dos parâmetros (entradas `secret-source.<nome>`
// com valor `pass:<path>`). O adapter só traduz — nenhum valor de secret é
// lido aqui nem em lugar nenhum do core.
type secretSourceAdapter struct {
	svc *iacapp.ConfigService
}

func (a secretSourceAdapter) SecretSources(ctx context.Context, env deploy.Env) (map[string]string, error) {
	keys, err := a.svc.List(ctx, iac.ConfigEnv(env))
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if name, path, ok := deployhttp.ParseSecretSourceEntry(k.Name, k.Value); ok {
			out[name] = path
		}
	}
	return out, nil
}
