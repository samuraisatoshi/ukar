package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func cmdDB(args []string) int {
	if len(args) == 0 {
		dbUsage()
		return 2
	}
	ctx := context.Background()
	switch args[0] {
	case "presets":
		printDBJSON(map[string]any{"presets": remotedb.Presets()})
		return 0
	case "status":
		return runDBStatus(ctx, args[1:], false)
	case "validate":
		return runDBStatus(ctx, args[1:], true)
	case "configure":
		return runDBConfigure(ctx, args[1:])
	case "bind-workspace":
		return runDBBindWorkspace(args[1:])
	case "-h", "--help", "help":
		dbUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown db subcommand: %s\n", args[0])
		dbUsage()
		return 2
	}
}

func dbUsage() {
	fmt.Print(`ukar-cli db — Autonomous BYO remote PostgreSQL setup and validation (offline, pre-boot)

Usage:
  ukar-cli db presets
  ukar-cli db status [--env-file <path>]
  ukar-cli db validate [--env-file <path>] [--no-probe]
  ukar-cli db configure --provider <local|neon|supabase|aiven|railway|custom> --dsn-stdin [--direct-dsn-stdin | --direct-dsn-env <VAR>] [--index-dsn-env <VAR>] [--pooler-mode direct|session|transaction] [--max-conns N] [--search-path S] [--host-id ID] [--env-file <path>]
  ukar-cli db bind-workspace --workspace <ID> --dir <abs-path> [--git-root <path>] [--vault-rel <rel>] [--bindings-file <path>]
`)
}

func printDBJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func defaultDBEnvPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot resolve home directory")
	}
	return filepath.Join(home, ".ukar", "env"), nil
}

func loadEnvMap(path string) map[string]string {
	out := map[string]string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		k, v, ok := strings.Cut(trim, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func configFromEnvFile(envPath string) postgres.Config {
	cfg := postgres.ConfigFromEnv()
	if envPath == "" {
		if p, err := defaultDBEnvPath(); err == nil {
			envPath = p
		}
	}
	m := loadEnvMap(envPath)
	if v := m["UKAR_PG_DSN"]; v != "" && os.Getenv("UKAR_PG_DSN") == "" {
		cfg.DSN = v
	}
	if v := m["UKAR_PG_DIRECT_DSN"]; v != "" && cfg.DirectDSN == "" {
		cfg.DirectDSN = v
	}
	if v := m["UKAR_INDEX_PG_DSN"]; v != "" && cfg.IndexDSN == "" {
		cfg.IndexDSN = v
	}
	if v := m["UKAR_INDEX_PG_DIRECT_DSN"]; v != "" && cfg.IndexDirectDSN == "" {
		cfg.IndexDirectDSN = v
	}
	if v := m["UKAR_PG_PROVIDER"]; v != "" && cfg.Provider == "" {
		cfg.Provider = remotedb.ProviderID(strings.ToLower(v))
	}
	if v := m["UKAR_PG_POOLER_MODE"]; v != "" && cfg.PoolerMode == "" {
		cfg.PoolerMode = remotedb.PoolerMode(strings.ToLower(v))
	}
	if v := m["UKAR_PG_SEARCH_PATH"]; v != "" && cfg.SearchPath == "" {
		cfg.SearchPath = v
	}
	if v := m["UKAR_HOST_ID"]; v != "" && cfg.HostID == "" {
		cfg.HostID = v
	}
	return cfg
}

func runDBStatus(ctx context.Context, args []string, requireValid bool) int {
	cfg := configFromEnvFile(flagStr(args, "--env-file", ""))
	probe := requireValid && !hasFlag(args, "--no-probe")
	rep := postgres.InspectDBConfig(ctx, cfg, probe)
	printDBJSON(rep)
	if requireValid && (!rep.Valid || len(rep.Issues) > 0) {
		return 1
	}
	return 0
}

func readLineSecret(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 8192))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func runDBConfigure(ctx context.Context, args []string) int {
	provider := strings.ToLower(strings.TrimSpace(flagStr(args, "--provider", "")))
	if provider == "" || !remotedb.IsValidProvider(provider) {
		fmt.Fprintf(os.Stderr, "error: --provider must be one of local, neon, supabase, aiven, railway, custom\n")
		return 2
	}
	preset, _ := remotedb.FindPreset(provider)
	dsn := ""
	if hasFlag(args, "--dsn-stdin") {
		var err error
		dsn, err = readLineSecret(os.Stdin)
		if err != nil || dsn == "" {
			fmt.Fprintln(os.Stderr, "error: failed to read non-empty DSN from stdin")
			return 2
		}
	} else if envVar := strings.TrimSpace(flagStr(args, "--dsn-env", "")); envVar != "" {
		dsn = strings.TrimSpace(os.Getenv(envVar))
	} else if provider == string(remotedb.ProviderLocal) {
		dsn = preset.ConnectHint
	}
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "error: supply --dsn-stdin or --dsn-env <VAR> (never pass DSN passwords on argv)")
		return 2
	}
	directDSN := ""
	if envVar := strings.TrimSpace(flagStr(args, "--direct-dsn-env", "")); envVar != "" {
		directDSN = strings.TrimSpace(os.Getenv(envVar))
	}
	indexDSN := ""
	if envVar := strings.TrimSpace(flagStr(args, "--index-dsn-env", "")); envVar != "" {
		indexDSN = strings.TrimSpace(os.Getenv(envVar))
	}
	pm := remotedb.PoolerMode(strings.ToLower(strings.TrimSpace(flagStr(args, "--pooler-mode", ""))))
	maxConns := int32(flagInt(args, "--max-conns", int(preset.DefaultMaxConns)))
	searchPath := strings.TrimSpace(flagStr(args, "--search-path", preset.SearchPath))
	hostID := strings.TrimSpace(flagStr(args, "--host-id", ""))
	envPath := strings.TrimSpace(flagStr(args, "--env-file", ""))
	if envPath == "" {
		var err error
		envPath, err = defaultDBEnvPath()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}

	cfg := postgres.Config{
		Provider:   remotedb.ProviderID(provider),
		DSN:        dsn,
		DirectDSN:  directDSN,
		IndexDSN:   indexDSN,
		PoolerMode: pm,
		MaxConns:   maxConns,
		SearchPath: searchPath,
		HostID:     hostID,
	}
	if err := postgres.UpsertDBEnv(envPath, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	rep := postgres.InspectDBConfig(ctx, cfg, false)
	printDBJSON(map[string]any{
		"ok":       rep.Valid,
		"env_path": envPath,
		"status":   rep,
	})
	return 0
}

func runDBBindWorkspace(args []string) int {
	wsID := strings.TrimSpace(flagStr(args, "--workspace", ""))
	dir := strings.TrimSpace(flagStr(args, "--dir", ""))
	if wsID == "" || dir == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli db bind-workspace --workspace <ID> --dir <abs-path> [--git-root <path>] [--vault-rel <rel>] [--bindings-file <path>]")
		return 2
	}
	path := strings.TrimSpace(flagStr(args, "--bindings-file", ""))
	b := postgres.HostBinding{
		WorkspaceID: wsID,
		HostID:      strings.TrimSpace(flagStr(args, "--host-id", postgres.ResolveHostID())),
		Directory:   dir,
		GitRoot:     strings.TrimSpace(flagStr(args, "--git-root", "")),
		VaultRel:    strings.TrimSpace(flagStr(args, "--vault-rel", "")),
	}
	if err := postgres.SaveLocalBinding(path, b); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if path == "" {
		path = postgres.DefaultLocalBindingsPath()
	}
	printDBJSON(map[string]any{
		"ok":            true,
		"bindings_file": path,
		"binding":       b,
	})
	return 0
}
