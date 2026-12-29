package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/remotedb"
)

// DBInspectReport summarizes database topology, security, and readiness without leaking credentials.
type DBInspectReport struct {
	Mode          remotedb.DBMode     `json:"mode"`
	Provider      remotedb.ProviderID `json:"provider,omitempty"`
	Host          string              `json:"host,omitempty"`
	Port          string              `json:"port,omitempty"`
	Database      string              `json:"database,omitempty"`
	TLSMode       string              `json:"tls_mode,omitempty"`
	PoolerMode    remotedb.PoolerMode `json:"pooler_mode,omitempty"`
	MaxConns      int32               `json:"max_conns"`
	SplitDB       bool                `json:"split_db"`
	IndexHost     string              `json:"index_host,omitempty"`
	HostID        string              `json:"host_id"`
	DirectDSNSet  bool                `json:"direct_dsn_set"`
	Reachable     bool                `json:"reachable"`
	LatencyMs     int64               `json:"latency_ms,omitempty"`
	Extensions    *ExtensionStatus    `json:"extensions,omitempty"`
	Valid         bool                `json:"valid"`
	Issues        []string            `json:"issues,omitempty"`
}

// UpsertDBEnv atomically updates DB-related environment variables inside envPath (mode 0600)
// while preserving all unrelated lines (for example AI provider API keys).
func UpsertDBEnv(envPath string, cfg Config) error {
	if err := remotedb.ValidateConfig(cfg.ToDomain()); err != nil {
		return fmt.Errorf("%s", remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN, cfg.IndexDSN, cfg.IndexDirectDSN))
	}
	if strings.TrimSpace(envPath) == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return fmt.Errorf("cannot resolve home directory for env file")
		}
		envPath = filepath.Join(home, ".ukar", "env")
	}

	updates := map[string]string{
		"UKAR_PG_DSN": strings.TrimSpace(cfg.DSN),
	}
	if d := strings.TrimSpace(cfg.DirectDSN); d != "" {
		updates["UKAR_PG_DIRECT_DSN"] = d
	}
	if d := strings.TrimSpace(cfg.IndexDSN); d != "" {
		updates["UKAR_INDEX_PG_DSN"] = d
	}
	if d := strings.TrimSpace(cfg.IndexDirectDSN); d != "" {
		updates["UKAR_INDEX_PG_DIRECT_DSN"] = d
	}
	if p := strings.TrimSpace(string(cfg.Provider)); p != "" {
		updates["UKAR_PG_PROVIDER"] = strings.ToLower(p)
	}
	if pm := strings.TrimSpace(string(cfg.PoolerMode)); pm != "" {
		updates["UKAR_PG_POOLER_MODE"] = strings.ToLower(pm)
	}
	if cfg.MaxConns > 0 {
		updates["UKAR_PG_MAX_CONNS"] = strconv.Itoa(int(cfg.MaxConns))
	}
	if sp := strings.TrimSpace(cfg.SearchPath); sp != "" {
		updates["UKAR_PG_SEARCH_PATH"] = sp
	}
	if hid := strings.TrimSpace(cfg.HostID); hid != "" {
		updates["UKAR_HOST_ID"] = strings.ToLower(hid)
	}

	existing := ""
	if raw, err := os.ReadFile(envPath); err == nil {
		existing = string(raw)
	}
	var kept []string
	for _, line := range strings.Split(existing, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			kept = append(kept, line)
			continue
		}
		k, _, ok := strings.Cut(trim, "=")
		if ok {
			if _, replace := updates[strings.TrimSpace(k)]; replace {
				continue
			}
		}
		kept = append(kept, line)
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	orderedKeys := []string{
		"UKAR_PG_PROVIDER",
		"UKAR_PG_DSN",
		"UKAR_PG_DIRECT_DSN",
		"UKAR_INDEX_PG_DSN",
		"UKAR_INDEX_PG_DIRECT_DSN",
		"UKAR_PG_POOLER_MODE",
		"UKAR_PG_MAX_CONNS",
		"UKAR_PG_SEARCH_PATH",
		"UKAR_HOST_ID",
	}
	for _, k := range orderedKeys {
		if v, ok := updates[k]; ok {
			kept = append(kept, k+"="+v)
		}
	}
	content := strings.Join(kept, "\n") + "\n"
	if err := os.MkdirAll(filepath.Dir(envPath), 0o700); err != nil {
		return fmt.Errorf("mkdir env dir: %w", err)
	}
	tmp := envPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write env tmp: %w", err)
	}
	if err := os.Rename(tmp, envPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename env file: %w", err)
	}
	return nil
}

// InspectDBConfig validates cfg and optionally probes connectivity + extensions without exposing secrets.
func InspectDBConfig(ctx context.Context, cfg Config, probe bool) DBInspectReport {
	rep := DBInspectReport{
		Mode:         cfg.EffectiveMode(),
		Provider:     cfg.Provider,
		MaxConns:     cfg.MaxConns,
		SplitDB:      cfg.IsSplitDB(),
		HostID:       ResolveHostID(),
		DirectDSNSet: strings.TrimSpace(cfg.DirectDSN) != "",
		Valid:        true,
	}
	if p, err := remotedb.ParseDSN(cfg.DSN); err == nil {
		rep.Host = p.Host
		rep.Port = p.Port
		rep.Database = p.Database
		rep.TLSMode = p.SSLMode
		if !p.IsLoopback && rep.TLSMode == "" {
			rep.TLSMode = "require (default)"
		}
		rep.PoolerMode = remotedb.InferPoolerMode(p, cfg.PoolerMode)
		if rep.MaxConns <= 0 && !p.IsLoopback {
			rep.MaxConns = remotedb.DefaultRemoteMaxConns
		}
		if rep.Provider == "" {
			if p.IsLoopback {
				rep.Provider = remotedb.ProviderLocal
			} else {
				rep.Provider = remotedb.ProviderCustom
			}
		}
	}
	if cfg.IsSplitDB() {
		if ip, err := remotedb.ParseDSN(cfg.IndexDSN); err == nil {
			rep.IndexHost = ip.Host + ":" + ip.Port
		}
	}
	if err := remotedb.ValidateConfig(cfg.ToDomain()); err != nil {
		rep.Valid = false
		rep.Issues = append(rep.Issues, remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN, cfg.IndexDSN, cfg.IndexDirectDSN))
		return rep
	}
	if _, merr := cfg.MigrationDSN(); merr != nil {
		rep.Valid = false
		rep.Issues = append(rep.Issues, remotedb.RedactCredentials(merr.Error(), cfg.DSN, cfg.DirectDSN))
	}
	if !probe {
		return rep
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	start := time.Now()
	pool, err := NewPool(pctx, cfg)
	if err != nil {
		rep.Reachable = false
		rep.Issues = append(rep.Issues, remotedb.RedactCredentials(err.Error(), cfg.DSN, cfg.DirectDSN))
		return rep
	}
	defer pool.Close()
	rep.Reachable = true
	rep.LatencyMs = time.Since(start).Milliseconds()

	ext, err := PreflightExtensions(pctx, pool)
	if err != nil {
		rep.Issues = append(rep.Issues, "extension preflight: "+err.Error())
		return rep
	}
	rep.Extensions = &ext
	if !ext.Ready() {
		rep.Issues = append(rep.Issues, "missing required extensions: "+strings.Join(ext.Missing(), ", "))
	}
	return rep
}
