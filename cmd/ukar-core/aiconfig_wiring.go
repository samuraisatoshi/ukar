package main

import (
	"context"
	"fmt"
	"strings"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

type aiConfigAdapter struct{}

func (aiConfigAdapter) Inspect(ctx context.Context, configPath string) (any, bool, error) {
	rep := infselect.InspectAIConfig(ctx, configPath)
	return rep, rep.Valid && len(rep.Issues) == 0, nil
}

func (aiConfigAdapter) SetRoles(ctx context.Context, req syshttp.AIConfigBatchRoleReq) (any, error) {
	cfg, target, err := infselect.LoadOrSeedAIConfig(req.ConfigPath)
	if err != nil {
		return nil, err
	}
	if def := strings.TrimSpace(req.DefaultProvider); def != "" {
		cfg.DefaultProvider = def
	}
	if r := strings.ToLower(strings.TrimSpace(req.Role)); r != "" {
		if !infselect.IsCanonicalRole(r) {
			return nil, fmt.Errorf("unknown role %q (valid: %s)", r, strings.Join(infselect.CanonicalRoles(), ", "))
		}
		if strings.TrimSpace(req.Provider) == "" || strings.TrimSpace(req.Model) == "" {
			return nil, fmt.Errorf("provider and model are required for role %q", r)
		}
		cfg.Roles[r] = domaininference.RoleConfig{
			Provider: strings.TrimSpace(req.Provider),
			Model:    strings.TrimSpace(req.Model),
			Think:    req.Think,
			NumCtx:   req.NumCtx,
		}
	}
	for rawRole, patch := range req.Roles {
		r := strings.ToLower(strings.TrimSpace(rawRole))
		if !infselect.IsCanonicalRole(r) {
			return nil, fmt.Errorf("unknown role %q (valid: %s)", rawRole, strings.Join(infselect.CanonicalRoles(), ", "))
		}
		prov := strings.TrimSpace(patch.Provider)
		model := strings.TrimSpace(patch.Model)
		if prov == "" || model == "" {
			return nil, fmt.Errorf("provider and model are required for role %q", r)
		}
		cfg.Roles[r] = domaininference.RoleConfig{
			Provider: prov,
			Model:    model,
			Think:    patch.Think,
			NumCtx:   patch.NumCtx,
		}
	}
	if err := infselect.SaveAIConfig(target, cfg); err != nil {
		return nil, err
	}
	return infselect.InspectAIConfig(ctx, target), nil
}

func (aiConfigAdapter) SetProvider(ctx context.Context, req syshttp.AIConfigProviderPatch) (any, error) {
	if strings.TrimSpace(req.APIKey) != "" {
		return nil, domaininference.ErrInlineSecret
	}
	cfg, target, err := infselect.LoadOrSeedAIConfig(req.ConfigPath)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	p := cfg.Providers[name]
	p.Kind = strings.TrimSpace(req.Kind)
	if req.BaseURL != "" {
		p.BaseURL = strings.TrimSpace(req.BaseURL)
	}
	if req.APIKeyEnv != "" {
		p.APIKeyEnv = strings.TrimSpace(req.APIKeyEnv)
	}
	if req.Protocol != "" {
		p.Protocol = strings.TrimSpace(req.Protocol)
	}
	if req.Command != "" {
		p.Command = strings.TrimSpace(req.Command)
	}
	if len(req.Args) > 0 {
		p.Args = req.Args
	}
	if req.ModelFlag != "" {
		p.ModelFlag = strings.TrimSpace(req.ModelFlag)
	}
	if req.SystemFlag != "" {
		p.SystemFlag = strings.TrimSpace(req.SystemFlag)
	}
	if req.PromptMode != "" {
		p.PromptMode = strings.TrimSpace(req.PromptMode)
	}
	if req.DefaultModel != "" {
		p.DefaultModel = strings.TrimSpace(req.DefaultModel)
	}
	if req.KeepAlive != "" {
		p.KeepAlive = strings.TrimSpace(req.KeepAlive)
	}
	if req.TimeoutSec > 0 {
		p.TimeoutSec = req.TimeoutSec
	}
	cfg.Providers[name] = p
	if err := infselect.SaveAIConfig(target, cfg); err != nil {
		return nil, err
	}
	return infselect.InspectAIConfig(ctx, target), nil
}
