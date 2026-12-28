package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

func cmdAI(args []string) int {
	if len(args) == 0 {
		aiUsage()
		return 2
	}
	ctx := context.Background()
	switch args[0] {
	case "providers":
		return runAIProviders(ctx, args[1:])
	case "status":
		return runAIStatus(ctx, args[1:])
	case "configure":
		return runAIConfigure(ctx, args[1:])
	case "set-role":
		return runAISetRole(ctx, args[1:])
	case "set-provider":
		return runAISetProvider(ctx, args[1:])
	case "set-key":
		return runAISetKey(ctx, args[1:])
	case "validate":
		return runAIValidate(ctx, args[1:])
	case "-h", "--help", "help":
		aiUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown ai subcommand: %s\n", args[0])
		aiUsage()
		return 2
	}
}

func aiUsage() {
	fmt.Print(`ukar-cli ai — Autonomous AI provider and heterogeneous per-role routing CLI (works offline, pre-boot)

Usage:
  ukar-cli ai providers [--config <path>]
  ukar-cli ai status [--config <path>]
  ukar-cli ai configure [--config <path>] [--default-provider <name>] [--role <role>=<provider>:<model>[,think=true|false][,num_ctx=N]]... [--json '<json>' | --json -]
  ukar-cli ai set-role --role <role> --provider <provider> --model <model> [--think true|false] [--num-ctx N] [--config <path>]
  ukar-cli ai set-provider --name <name> --kind <kind> [--base-url URL] [--api-key-env VAR] [--protocol P] [--command BIN] [--args a,b] [--model-flag F] [--system-flag F] [--prompt-mode stdin|arg] [--default-model M] [--timeout-sec N] [--config <path>]
  ukar-cli ai set-key [--provider <name>] [--env-var <VAR>] --api-key-stdin [--env-file <path>]
  ukar-cli ai validate [--config <path>]
`)
}

func flagStrAll(args []string, flag string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		if args[i] == flag && i+1 < len(args) {
			out = append(out, args[i+1])
			i++
		}
	}
	return out
}

func printAIJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func runAIProviders(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	rep := infrainference.InspectAIConfig(ctx, cfgPath)
	printAIJSON(map[string]any{
		"config_path":      rep.ConfigPath,
		"default_provider": rep.DefaultProvider,
		"canonical_roles":  rep.CanonicalRoles,
		"providers":        rep.Providers,
	})
	return 0
}

func runAIStatus(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	rep := infrainference.InspectAIConfig(ctx, cfgPath)
	printAIJSON(rep)
	return 0
}

func runAIValidate(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	rep := infrainference.InspectAIConfig(ctx, cfgPath)
	printAIJSON(rep)
	if !rep.Valid || len(rep.Issues) > 0 {
		return 1
	}
	return 0
}

type aiConfigureJSON struct {
	DefaultProvider string                                    `json:"default_provider,omitempty"`
	Providers       map[string]domaininference.ProviderConfig `json:"providers,omitempty"`
	Roles           map[string]domaininference.RoleConfig     `json:"roles,omitempty"`
}

func runAIConfigure(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	cfg, target, err := infrainference.LoadOrSeedAIConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if jsonArg := flagStr(args, "--json", ""); jsonArg != "" {
		var raw []byte
		if jsonArg == "-" {
			raw, err = io.ReadAll(os.Stdin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error reading stdin: %v\n", err)
				return 1
			}
		} else {
			raw = []byte(jsonArg)
		}
		var payload aiConfigureJSON
		if err := json.Unmarshal(raw, &payload); err != nil {
			fmt.Fprintf(os.Stderr, "error parsing --json: %v\n", err)
			return 2
		}
		if def := strings.TrimSpace(payload.DefaultProvider); def != "" {
			cfg.DefaultProvider = def
		}
		for name, p := range payload.Providers {
			if strings.TrimSpace(p.APIKey) != "" {
				fmt.Fprintf(os.Stderr, "error: inline api_key forbidden for provider %q; use api_key_env and 'ukar-cli ai set-key --api-key-stdin'\n", name)
				return 2
			}
			cfg.Providers[strings.TrimSpace(name)] = p
		}
		for role, rc := range payload.Roles {
			r := strings.ToLower(strings.TrimSpace(role))
			if !infrainference.IsCanonicalRole(r) {
				fmt.Fprintf(os.Stderr, "error: unknown role %q (valid: %s)\n", role, strings.Join(infrainference.CanonicalRoles(), ", "))
				return 2
			}
			cfg.Roles[r] = rc
		}
	}

	if def := strings.TrimSpace(flagStr(args, "--default-provider", "")); def != "" {
		cfg.DefaultProvider = def
	}
	for _, spec := range flagStrAll(args, "--role") {
		role, rc, perr := infrainference.ParseRoleSpec(spec)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", perr)
			return 2
		}
		cfg.Roles[role] = rc
	}

	if err := infrainference.SaveAIConfig(target, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	printAIJSON(infrainference.InspectAIConfig(ctx, target))
	return 0
}

func runAISetRole(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	role := strings.ToLower(strings.TrimSpace(flagStr(args, "--role", "")))
	prov := strings.TrimSpace(flagStr(args, "--provider", ""))
	model := strings.TrimSpace(flagStr(args, "--model", ""))
	if role == "" || prov == "" || model == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli ai set-role --role <role> --provider <provider> --model <model> [--think true|false] [--num-ctx N] [--config <path>]")
		return 2
	}
	if !infrainference.IsCanonicalRole(role) {
		fmt.Fprintf(os.Stderr, "error: unknown role %q (valid: %s)\n", role, strings.Join(infrainference.CanonicalRoles(), ", "))
		return 2
	}
	cfg, target, err := infrainference.LoadOrSeedAIConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	rc := domaininference.RoleConfig{Provider: prov, Model: model}
	if rawThink := strings.TrimSpace(flagStr(args, "--think", "")); rawThink != "" {
		b, perr := strconv.ParseBool(rawThink)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "error: invalid --think %q\n", rawThink)
			return 2
		}
		rc.Think = &b
	}
	if n := flagInt(args, "--num-ctx", 0); n > 0 {
		rc.NumCtx = n
	}
	cfg.Roles[role] = rc
	if err := infrainference.SaveAIConfig(target, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	printAIJSON(infrainference.InspectAIConfig(ctx, target))
	return 0
}

func runAISetProvider(ctx context.Context, args []string) int {
	cfgPath := flagStr(args, "--config", "")
	name := strings.TrimSpace(flagStr(args, "--name", ""))
	kind := strings.TrimSpace(flagStr(args, "--kind", ""))
	if name == "" || kind == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli ai set-provider --name <name> --kind <kind> [options]")
		return 2
	}
	cfg, target, err := infrainference.LoadOrSeedAIConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	p := cfg.Providers[name]
	p.Kind = kind
	if v := strings.TrimSpace(flagStr(args, "--base-url", "")); v != "" {
		p.BaseURL = v
	}
	if v := strings.TrimSpace(flagStr(args, "--api-key-env", "")); v != "" {
		p.APIKeyEnv = v
	}
	if v := strings.TrimSpace(flagStr(args, "--protocol", "")); v != "" {
		p.Protocol = v
	}
	if v := strings.TrimSpace(flagStr(args, "--command", "")); v != "" {
		p.Command = v
	}
	if v := strings.TrimSpace(flagStr(args, "--args", "")); v != "" {
		p.Args = strings.Split(v, ",")
	}
	if v := strings.TrimSpace(flagStr(args, "--model-flag", "")); v != "" {
		p.ModelFlag = v
	}
	if v := strings.TrimSpace(flagStr(args, "--system-flag", "")); v != "" {
		p.SystemFlag = v
	}
	if v := strings.TrimSpace(flagStr(args, "--prompt-mode", "")); v != "" {
		p.PromptMode = v
	}
	if v := strings.TrimSpace(flagStr(args, "--default-model", "")); v != "" {
		p.DefaultModel = v
	}
	if n := flagInt(args, "--timeout-sec", 0); n > 0 {
		p.TimeoutSec = n
	}
	cfg.Providers[name] = p
	if err := infrainference.SaveAIConfig(target, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	printAIJSON(infrainference.InspectAIConfig(ctx, target))
	return 0
}

func runAISetKey(_ context.Context, args []string) int {
	if !hasFlag(args, "--api-key-stdin") {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli ai set-key [--provider <name> | --env-var <VAR>] --api-key-stdin [--env-file <path>]")
		return 2
	}
	envVar := strings.TrimSpace(flagStr(args, "--env-var", ""))
	if envVar == "" {
		provName := strings.TrimSpace(flagStr(args, "--provider", ""))
		if provName == "" {
			fmt.Fprintln(os.Stderr, "error: pass --env-var <VAR> or --provider <name>")
			return 2
		}
		cfg, _, err := infrainference.LoadOrSeedAIConfig(flagStr(args, "--config", ""))
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		p, ok := cfg.Providers[provName]
		if !ok || strings.TrimSpace(p.APIKeyEnv) == "" {
			fmt.Fprintf(os.Stderr, "error: provider %q has no api_key_env configured\n", provName)
			return 2
		}
		envVar = strings.TrimSpace(p.APIKeyEnv)
	}
	secret, err := readSecretFromReader(os.Stdin)
	if err != nil || secret == "" {
		fmt.Fprintln(os.Stderr, "error: failed to read non-empty API key from stdin")
		return 2
	}
	envPath := strings.TrimSpace(flagStr(args, "--env-file", ""))
	if envPath == "" {
		home, herr := os.UserHomeDir()
		if herr != nil || home == "" {
			fmt.Fprintln(os.Stderr, "error: cannot resolve home directory")
			return 1
		}
		envPath = filepath.Join(home, ".ukar", "env")
	}
	if err := infrainference.UpsertEnvSecret(envPath, envVar, secret); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	printAIJSON(map[string]any{
		"ok":       true,
		"env_var":  envVar,
		"env_path": envPath,
	})
	return 0
}
