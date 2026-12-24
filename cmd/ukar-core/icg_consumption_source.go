package main

import (
	"context"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// icg_consumption_source.go — composition-root adapter for
// CD-SHARED-RESOURCE-REGISTRY: traduz manifests + registry de parâmetros na
// visão de consumo que a derivação do grafo espera.
//
// Uma env var só conta como consumo do Parameter Manager quando a chave EXISTE
// no registry daquele env — sem isso, qualquer variável de ambiente viraria
// parâmetro compartilhado e o grafo encheria de ruído.

type manifestReader interface {
	List(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error)
}

type configKeyReader interface {
	List(ctx context.Context, env iac.ConfigEnv) ([]iac.ConfigKey, error)
}

type icgConsumptionSource struct {
	manifests manifestReader
	configs   configKeyReader
}

func (s icgConsumptionSource) Consumptions(ctx context.Context, env string) ([]icgapp.ServiceConsumption, error) {
	manifests, err := s.manifests.List(ctx, deploy.Env(env))
	if err != nil {
		return nil, err
	}

	paramKeys := map[string]bool{}
	if s.configs != nil {
		keys, err := s.configs.List(ctx, iac.ConfigEnv(env))
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			paramKeys[k.Name] = true
		}
	}

	out := make([]icgapp.ServiceConsumption, 0, len(manifests))
	for _, m := range manifests {
		c := icgapp.ServiceConsumption{Service: m.Service, Workload: string(m.WorkloadType)}
		for _, ev := range m.EnvVars {
			switch {
			case ev.Secret:
				// referência crua: a derivação decide o que é nome válido e o
				// que é máscara (finding)
				c.SecretRefs = append(c.SecretRefs, ev.Value)
			case paramKeys[ev.Key]:
				c.ParamKeys = append(c.ParamKeys, ev.Key)
			}
		}
		out = append(out, c)
	}
	return out, nil
}
