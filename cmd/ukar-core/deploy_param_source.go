package main

import (
	"context"

	iacapp "github.com/samuraisatoshi/ukar/internal/app/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
)

// deploy_param_source.go — composition-root adapter for
// CD-DEPLOY-MANIFEST-PARAM-GOVERNANCE-GATE: as declarações de reference de
// ParamRef vivem no mesmo registry iac_config dos demais parâmetros (entradas
// `param-reference.<key>` com valor `<reference>`, em claro — reference não é
// secret). O adapter só traduz.
type paramReferenceAdapter struct {
	svc *iacapp.ConfigService
}

func (a paramReferenceAdapter) ParamReferences(ctx context.Context, env deploy.Env) (map[string]string, error) {
	keys, err := a.svc.List(ctx, iac.ConfigEnv(env))
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if key, reference, ok := deployhttp.ParseParamReferenceEntry(k.Name, k.Value); ok {
			out[key] = reference
		}
	}
	return out, nil
}
