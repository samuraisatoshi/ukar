// Package remotedb defines pure domain types, provider presets, and safety
// policies for BYO remote PostgreSQL backends (EP-REMOTE-DB-01).
//
// Layering rule: stdlib-only. Never import internal/infra or internal/app.
package remotedb

import "strings"

// ProviderID identifies a supported PostgreSQL backend preset.
type ProviderID string

const (
	ProviderLocal    ProviderID = "local"
	ProviderNeon     ProviderID = "neon"
	ProviderSupabase ProviderID = "supabase"
	ProviderAiven    ProviderID = "aiven"
	ProviderRailway  ProviderID = "railway"
	ProviderCustom   ProviderID = "custom"
)

// DBMode classifies the active database topology.
type DBMode string

const (
	DBModeLocal         DBMode = "local"
	DBModeRemoteUnified DBMode = "remote_unified"
	DBModeRemoteSplit   DBMode = "remote_split"
)

// PoolerMode describes how the PostgreSQL endpoint pools connections.
type PoolerMode string

const (
	PoolerDirect      PoolerMode = "direct"
	PoolerSession     PoolerMode = "session"
	PoolerTransaction PoolerMode = "transaction"
)

// Preset documents connection defaults and safe hints for one PostgreSQL backend.
type Preset struct {
	ID                    ProviderID `json:"id"`
	DisplayName           string     `json:"display_name"`
	DefaultPooler         PoolerMode `json:"default_pooler"`
	DefaultMaxConns       int32      `json:"default_max_conns"`
	RequiresTLS           bool       `json:"requires_tls"`
	NeedsDirectForMigrate bool       `json:"needs_direct_for_migrate"`
	SearchPath            string     `json:"search_path"`
	FreeTierHint          string     `json:"free_tier_hint"`
	ConnectHint           string     `json:"connect_hint"`
}

const (
	DefaultRemoteMaxConns   int32 = 5
	DefaultRemoteSearchPath       = "public,extensions"
)

var builtinPresets = []Preset{
	{
		ID:                    ProviderLocal,
		DisplayName:           "Local PostgreSQL",
		DefaultPooler:         PoolerDirect,
		DefaultMaxConns:       0,
		RequiresTLS:           false,
		NeedsDirectForMigrate: false,
		SearchPath:            "public",
		FreeTierHint:          "Self-hosted on loopback; zero cloud cost.",
		ConnectHint:           "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable",
	},
	{
		ID:                    ProviderNeon,
		DisplayName:           "Neon (Serverless PostgreSQL)",
		DefaultPooler:         PoolerTransaction,
		DefaultMaxConns:       DefaultRemoteMaxConns,
		RequiresTLS:           true,
		NeedsDirectForMigrate: true,
		SearchPath:            DefaultRemoteSearchPath,
		FreeTierHint:          "Free: 1 GB per project, 100 CU-hours/mo, auto-wake on query.",
		ConnectHint:           "Use pooled DSN for UKAR_PG_DSN and unpooled direct DSN for UKAR_PG_DIRECT_DSN (sslmode=require).",
	},
	{
		ID:                    ProviderSupabase,
		DisplayName:           "Supabase (BYOS)",
		DefaultPooler:         PoolerSession,
		DefaultMaxConns:       DefaultRemoteMaxConns,
		RequiresTLS:           true,
		NeedsDirectForMigrate: true,
		SearchPath:            DefaultRemoteSearchPath,
		FreeTierHint:          "Free: 500 MB (pauses after 7d idle). Prefer Split DB mode on free tier.",
		ConnectHint:           "Copy Session Pooler URI (:5432) for IPv4 or set UKAR_PG_DIRECT_DSN when using Transaction Pooler (:6543).",
	},
	{
		ID:                    ProviderAiven,
		DisplayName:           "Aiven for PostgreSQL",
		DefaultPooler:         PoolerDirect,
		DefaultMaxConns:       DefaultRemoteMaxConns,
		RequiresTLS:           true,
		NeedsDirectForMigrate: false,
		SearchPath:            "public",
		FreeTierHint:          "Free: 1 GB disk, 1 vCPU / 1 GB RAM, max 20 connections.",
		ConnectHint:           "Copy the service URI with sslmode=require from the Aiven console.",
	},
	{
		ID:                    ProviderRailway,
		DisplayName:           "Railway PostgreSQL (pgvector)",
		DefaultPooler:         PoolerDirect,
		DefaultMaxConns:       DefaultRemoteMaxConns,
		RequiresTLS:           true,
		NeedsDirectForMigrate: false,
		SearchPath:            "public",
		FreeTierHint:          "Usage-based (no permanent free tier); ~$10-15/mo for 1 GB RAM.",
		ConnectHint:           "Use the public proxy TCP URI with sslmode=require from Railway.",
	},
	{
		ID:                    ProviderCustom,
		DisplayName:           "Custom Remote PostgreSQL (RDS / Cloud SQL / VPS)",
		DefaultPooler:         PoolerDirect,
		DefaultMaxConns:       DefaultRemoteMaxConns,
		RequiresTLS:           true,
		NeedsDirectForMigrate: false,
		SearchPath:            DefaultRemoteSearchPath,
		FreeTierHint:          "Bring your own PostgreSQL 14+ with pgvector and pg_trgm extensions.",
		ConnectHint:           "Provide postgres://user:pass@host:5432/db?sslmode=require (or Tailscale private host).",
	},
}

// Presets returns a copy of all supported PostgreSQL provider presets.
func Presets() []Preset {
	out := make([]Preset, len(builtinPresets))
	copy(out, builtinPresets)
	return out
}

// FindPreset returns the preset matching id (case-insensitive).
func FindPreset(id string) (Preset, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, p := range builtinPresets {
		if string(p.ID) == norm {
			return p, true
		}
	}
	return Preset{}, false
}

// IsValidProvider reports whether id names a supported provider preset.
func IsValidProvider(id string) bool {
	_, ok := FindPreset(id)
	return ok
}

// IsValidPoolerMode reports whether mode is empty or a recognized pooler mode.
func IsValidPoolerMode(mode PoolerMode) bool {
	switch PoolerMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case "", PoolerDirect, PoolerSession, PoolerTransaction:
		return true
	default:
		return false
	}
}
