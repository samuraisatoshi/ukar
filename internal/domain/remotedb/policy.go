package remotedb

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

var (
	// ErrInvalidDSN is returned when a PostgreSQL connection string cannot be parsed.
	ErrInvalidDSN = errors.New("remotedb: invalid PostgreSQL DSN")
	// ErrRemoteTLSRequired is returned when a remote non-loopback DSN disables TLS.
	ErrRemoteTLSRequired = errors.New("remotedb: remote PostgreSQL requires TLS (sslmode=require or verify-full)")
	// ErrInlineSecretForbidden is returned when declarative config contains a literal DSN or password.
	ErrInlineSecretForbidden = errors.New("remotedb: inline secret is forbidden; use env var names and ~/.ukar/env (0600)")
	// ErrTransactionPoolerMigrate is returned when migrations target a transaction pooler without DirectDSN.
	ErrTransactionPoolerMigrate = errors.New("remotedb: schema migrations over a transaction pooler require UKAR_PG_DIRECT_DSN")
	// ErrUnknownProvider is returned when a provider ID does not match a known preset.
	ErrUnknownProvider = errors.New("remotedb: unknown database provider")
)

// Config holds runtime database configuration (credentials come from env or stdin, never YAML).
type Config struct {
	Provider       ProviderID
	DSN            string
	DirectDSN      string
	IndexDSN       string
	IndexDirectDSN string
	PoolerMode     PoolerMode
	MaxConns       int32
	SearchPath     string
	HostID         string
}

// DeclarativeConfig represents secret-free database metadata suitable for YAML files.
type DeclarativeConfig struct {
	Provider       string `yaml:"provider,omitempty" json:"provider,omitempty"`
	DSNEnv         string `yaml:"dsn_env,omitempty" json:"dsn_env,omitempty"`
	DirectDSNEnv   string `yaml:"direct_dsn_env,omitempty" json:"direct_dsn_env,omitempty"`
	IndexDSNEnv    string `yaml:"index_dsn_env,omitempty" json:"index_dsn_env,omitempty"`
	PoolerMode     string `yaml:"pooler_mode,omitempty" json:"pooler_mode,omitempty"`
	MaxConns       int32  `yaml:"max_conns,omitempty" json:"max_conns,omitempty"`
	SearchPath     string `yaml:"search_path,omitempty" json:"search_path,omitempty"`
	DSN            string `yaml:"dsn,omitempty" json:"dsn,omitempty"`
	Password       string `yaml:"password,omitempty" json:"password,omitempty"`
	DirectDSN      string `yaml:"direct_dsn,omitempty" json:"direct_dsn,omitempty"`
	IndexDSN       string `yaml:"index_dsn,omitempty" json:"index_dsn,omitempty"`
}

// ValidateDeclarative rejects any inline DSN or password embedded in YAML/JSON config.
func ValidateDeclarative(c DeclarativeConfig) error {
	if strings.TrimSpace(c.DSN) != "" || strings.TrimSpace(c.Password) != "" ||
		strings.TrimSpace(c.DirectDSN) != "" || strings.TrimSpace(c.IndexDSN) != "" {
		return ErrInlineSecretForbidden
	}
	if p := strings.TrimSpace(c.Provider); p != "" && !IsValidProvider(p) {
		return fmt.Errorf("%w: %q", ErrUnknownProvider, p)
	}
	if !IsValidPoolerMode(PoolerMode(c.PoolerMode)) {
		return fmt.Errorf("remotedb: invalid pooler_mode %q", c.PoolerMode)
	}
	return nil
}

// ParsedDSN carries the non-secret structural parts of a PostgreSQL URL.
type ParsedDSN struct {
	Scheme     string
	Host       string
	Port       string
	Database   string
	User       string
	Password   string
	SSLMode    string
	SearchPath string
	IsLoopback bool
}

// ParseDSN parses postgres:// or postgresql:// URLs without echoing secrets on error.
func ParseDSN(raw string) (ParsedDSN, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedDSN{}, fmt.Errorf("%w: empty DSN", ErrInvalidDSN)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ParsedDSN{}, fmt.Errorf("%w: %s", ErrInvalidDSN, MaskDSN(err.Error()))
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "postgres" && scheme != "postgresql" {
		return ParsedDSN{}, fmt.Errorf("%w: unsupported scheme %q (expected postgres:// or postgresql://)", ErrInvalidDSN, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return ParsedDSN{}, fmt.Errorf("%w: missing host", ErrInvalidDSN)
	}
	q := u.Query()
	var pass string
	if u.User != nil {
		pass, _ = u.User.Password()
	}
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	db := strings.TrimPrefix(u.Path, "/")
	return ParsedDSN{
		Scheme:     scheme,
		Host:       host,
		Port:       port,
		Database:   db,
		User:       u.User.Username(),
		Password:   pass,
		SSLMode:    strings.ToLower(strings.TrimSpace(q.Get("sslmode"))),
		SearchPath: strings.TrimSpace(q.Get("search_path")),
		IsLoopback: IsLoopbackHost(host),
	}, nil
}

// IsLoopbackHost reports whether host targets the local machine.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if h == "" || h == "localhost" || h == "host.docker.internal" || strings.HasPrefix(h, "/") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// InferPoolerMode determines whether a DSN targets a transaction, session, or direct endpoint.
func InferPoolerMode(parsed ParsedDSN, explicit PoolerMode) PoolerMode {
	norm := PoolerMode(strings.ToLower(strings.TrimSpace(string(explicit))))
	if norm == PoolerDirect || norm == PoolerSession || norm == PoolerTransaction {
		return norm
	}
	host := strings.ToLower(parsed.Host)
	// Supavisor transaction pooler runs on :6543; Neon pooler hosts contain "-pooler.".
	if parsed.Port == "6543" || strings.Contains(host, "-pooler.") {
		return PoolerTransaction
	}
	if strings.Contains(host, ".pooler.supabase.com") {
		return PoolerSession
	}
	return PoolerDirect
}

// ValidateConfig enforces TLS on remote hosts, valid provider/pooler settings, and index DSN checks.
func ValidateConfig(cfg Config) error {
	if p := strings.TrimSpace(string(cfg.Provider)); p != "" && !IsValidProvider(p) {
		return fmt.Errorf("%w: %q", ErrUnknownProvider, p)
	}
	if !IsValidPoolerMode(cfg.PoolerMode) {
		return fmt.Errorf("remotedb: invalid pooler_mode %q", cfg.PoolerMode)
	}
	parsed, err := ParseDSN(cfg.DSN)
	if err != nil {
		return err
	}
	if !parsed.IsLoopback && parsed.SSLMode == "disable" {
		return fmt.Errorf("%w: host %s", ErrRemoteTLSRequired, parsed.Host)
	}
	if strings.TrimSpace(cfg.DirectDSN) != "" {
		dp, derr := ParseDSN(cfg.DirectDSN)
		if derr != nil {
			return fmt.Errorf("direct_dsn: %w", derr)
		}
		if !dp.IsLoopback && dp.SSLMode == "disable" {
			return fmt.Errorf("%w: direct host %s", ErrRemoteTLSRequired, dp.Host)
		}
	}
	if strings.TrimSpace(cfg.IndexDSN) != "" {
		ip, ierr := ParseDSN(cfg.IndexDSN)
		if ierr != nil {
			return fmt.Errorf("index_dsn: %w", ierr)
		}
		if !ip.IsLoopback && ip.SSLMode == "disable" {
			return fmt.Errorf("%w: index host %s", ErrRemoteTLSRequired, ip.Host)
		}
	}
	if strings.TrimSpace(cfg.IndexDirectDSN) != "" {
		idp, iderr := ParseDSN(cfg.IndexDirectDSN)
		if iderr != nil {
			return fmt.Errorf("index_direct_dsn: %w", iderr)
		}
		if !idp.IsLoopback && idp.SSLMode == "disable" {
			return fmt.Errorf("%w: index direct host %s", ErrRemoteTLSRequired, idp.Host)
		}
	}
	return nil
}

// MigrationDSN selects the DSN for schema migrations, refusing transaction poolers without DirectDSN.
func MigrationDSN(cfg Config) (string, error) {
	if err := ValidateConfig(cfg); err != nil {
		return "", err
	}
	if d := strings.TrimSpace(cfg.DirectDSN); d != "" {
		return NormalizeRuntimeDSN(d, cfg.SearchPath)
	}
	parsed, err := ParseDSN(cfg.DSN)
	if err != nil {
		return "", err
	}
	if InferPoolerMode(parsed, cfg.PoolerMode) == PoolerTransaction {
		return "", fmt.Errorf("%w: host %s:%s", ErrTransactionPoolerMigrate, parsed.Host, parsed.Port)
	}
	return NormalizeRuntimeDSN(cfg.DSN, cfg.SearchPath)
}

// EffectiveMode classifies cfg into local, remote_unified, or remote_split.
func EffectiveMode(cfg Config) DBMode {
	if strings.TrimSpace(cfg.IndexDSN) != "" {
		return DBModeRemoteSplit
	}
	parsed, err := ParseDSN(cfg.DSN)
	if err == nil && !parsed.IsLoopback {
		return DBModeRemoteUnified
	}
	return DBModeLocal
}

// NormalizeRuntimeDSN defaults sslmode=require for remote hosts and appends search_path when provided.
func NormalizeRuntimeDSN(raw, searchPath string) (string, error) {
	parsed, err := ParseDSN(raw)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(strings.TrimSpace(raw))
	q := u.Query()
	if !parsed.IsLoopback && parsed.SSLMode == "" {
		q.Set("sslmode", "require")
	}
	sp := strings.TrimSpace(searchPath)
	if sp == "" && !parsed.IsLoopback {
		sp = DefaultRemoteSearchPath
	}
	if sp != "" && parsed.SearchPath == "" {
		q.Set("search_path", sp)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// MaskDSN strips the password portion of a PostgreSQL URL for safe logging and error output.
func MaskDSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" {
		return trimmed
	}
	if u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			u.User = url.UserPassword(u.User.Username(), "***")
		}
	}
	return strings.Replace(u.String(), "%2A%2A%2A", "***", 1)
}

// RedactCredentials replaces any raw or URL-encoded password from dsns found inside s with "***".
func RedactCredentials(s string, dsns ...string) string {
	out := s
	for _, raw := range dsns {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		parsed, err := ParseDSN(raw)
		if err != nil || parsed.Password == "" {
			continue
		}
		out = strings.ReplaceAll(out, parsed.Password, "***")
		enc := url.QueryEscape(parsed.Password)
		if enc != parsed.Password {
			out = strings.ReplaceAll(out, enc, "***")
		}
		out = strings.ReplaceAll(out, raw, MaskDSN(raw))
	}
	return out
}
