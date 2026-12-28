// Package extplugin defines the generic domain contract for external out-of-process plugins.
package extplugin

import (
	"context"
	"errors"
)

// ErrUnavailable wraps missing, outdated, or broken external plugin binary errors.
var ErrUnavailable = errors.New("external plugin unavailable")

// PluginDescriptor declares an external plugin binary, floor version, and contract links.
type PluginDescriptor struct {
	Name             string   `json:"name" yaml:"name"`
	Binary           string   `json:"binary,omitempty" yaml:"binary,omitempty"`
	EnvBin           string   `json:"env_bin,omitempty" yaml:"env_bin,omitempty"`
	EnvMCPCmd        string   `json:"env_mcp_cmd,omitempty" yaml:"env_mcp_cmd,omitempty"`
	EnvHTTPURL       string   `json:"env_http_url,omitempty" yaml:"env_http_url,omitempty"`
	EnvUnixSocket    string   `json:"env_unix_socket,omitempty" yaml:"env_unix_socket,omitempty"`
	EnvAuthToken     string   `json:"env_auth_token,omitempty" yaml:"env_auth_token,omitempty"`
	EnvAuthTokenFile string   `json:"env_auth_token_file,omitempty" yaml:"env_auth_token_file,omitempty"`
	CapabilitiesURI  string   `json:"capabilities_uri,omitempty" yaml:"capabilities_uri,omitempty"`
	CapabilitiesPath string   `json:"capabilities_path,omitempty" yaml:"capabilities_path,omitempty"`
	EnableEnvVar     string   `json:"enable_env_var,omitempty" yaml:"enable_env_var,omitempty"`
	MinVersion       string   `json:"min_version" yaml:"min_version"`
	RequiredFeatures []string `json:"required_features,omitempty" yaml:"required_features,omitempty"`
	InstallHint      string   `json:"install_hint,omitempty" yaml:"install_hint,omitempty"`
	ContractIDs      []string `json:"contract_ids,omitempty" yaml:"contract_ids,omitempty"`
	MCPArgs          []string `json:"mcp_args,omitempty" yaml:"mcp_args,omitempty"`
	DefaultHTTPURL   string   `json:"default_http_url,omitempty" yaml:"default_http_url,omitempty"`
}

// Capabilities mirrors the generic JSON returned by `<plugin> capabilities`.
type Capabilities struct {
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	StoreSchemaVersion int      `json:"store_schema_version"`
	MCPProtocolVersion string   `json:"mcp_protocol_version"`
	Transports         []string `json:"transports"`
	CLIOnly            []string `json:"cli_only"`
	Tools              []string `json:"tools"`
	Resources          []string `json:"resources"`
	Prompts            []string `json:"prompts"`
	Harnesses          []string `json:"harnesses"`
	Features           []string `json:"features"`
}

// Binary is a located, version-checked external plugin executable.
type Binary struct {
	Path         string
	SHA256       string
	Capabilities Capabilities
}

// PluginStatus summarizes optional plugin availability for healthcheck without failing core health.
type PluginStatus struct {
	State       string   `json:"state"` // "installed" | "outdated" | "not_installed" | "error"
	Enabled     bool     `json:"enabled,omitempty"`
	Transport   string   `json:"transport,omitempty"` // "binary" | "mcp-stdio" | "af-unix" | "http"
	Path        string   `json:"path,omitempty"`
	Version     string   `json:"version,omitempty"`
	MinVersion  string   `json:"min_version"`
	Transports  []string `json:"transports,omitempty"`
	Features    []string `json:"features,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	Suggestion  string   `json:"suggestion,omitempty"`
	InstallHint string   `json:"install_hint,omitempty"`
	CheckedAt   string   `json:"checked_at,omitempty"`
}

// DoctorCheck is one diagnostic check from `<plugin> doctor`.
type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// DoctorReport mirrors the read-only JSON returned by `<plugin> doctor`.
type DoctorReport struct {
	OK     bool          `json:"ok"`
	Repo   string        `json:"repo"`
	Checks []DoctorCheck `json:"checks"`
}

// RefTag is one external correlation tag (`key=value`).
type RefTag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ExportFrontier is a frontier entry from `<plugin> export`.
type ExportFrontier struct {
	Campaign  string             `json:"campaign"`
	Variant   string             `json:"variant"`
	Claim     string             `json:"claim"`
	Metrics   map[string]float64 `json:"metrics"`
	CreatedAt int64              `json:"created_at"`
	Refs      []RefTag           `json:"refs"`
}

// ExportRejection is a rejection entry from `<plugin> export`.
type ExportRejection struct {
	Campaign  string   `json:"campaign"`
	Variant   string   `json:"variant"`
	Claim     string   `json:"claim"`
	Reason    string   `json:"reason"`
	CreatedAt int64    `json:"created_at"`
	Refs      []RefTag `json:"refs"`
}

// ExportPromotion is a promotion entry from `<plugin> export`.
type ExportPromotion struct {
	Campaign  string   `json:"campaign"`
	Variant   string   `json:"variant"`
	Dest      string   `json:"dest"`
	Kind      string   `json:"kind"`
	Phase     string   `json:"phase"`
	Status    string   `json:"status"`
	Forced    bool     `json:"forced"`
	Reason    *string  `json:"reason"`
	Commit    *string  `json:"commit"`
	CreatedAt int64    `json:"created_at"`
	Refs      []RefTag `json:"refs"`
}

// ExportSpend is a token spend entry from `<plugin> export`.
type ExportSpend struct {
	Campaign  string   `json:"campaign"`
	ID        int64    `json:"id"`
	Agent     string   `json:"agent"`
	Tokens    uint64   `json:"tokens"`
	Note      string   `json:"note"`
	CreatedAt int64    `json:"created_at"`
	Refs      []RefTag `json:"refs"`
}

// ExportPayload mirrors the generic JSON returned by `<plugin> export --layout json`.
type ExportPayload struct {
	SchemaVersion int               `json:"schema_version"`
	Repo          string            `json:"repo"`
	Campaigns     []string          `json:"campaigns"`
	Frontier      []ExportFrontier  `json:"frontier"`
	Rejections    []ExportRejection `json:"rejections"`
	Promotions    []ExportPromotion `json:"promotions"`
	Spends        []ExportSpend     `json:"spends"`
}

// ExportOptions filters a `<plugin> export` invocation.
type ExportOptions struct {
	Campaign string
	Include  string // all | frontier | rejections | promotions | spends
	Since    string // Unix ms or UTC ISO-8601
	Refs     []string
}

// RunnerPort locates and invokes an external plugin out-of-process.
type RunnerPort interface {
	Locate(ctx context.Context, desc PluginDescriptor) (Binary, error)
	ProbeStatus(ctx context.Context, desc PluginDescriptor) PluginStatus
	Doctor(ctx context.Context, binPath, repoPath string) (DoctorReport, error)
	Export(ctx context.Context, binPath, repoPath string, opts ExportOptions) (ExportPayload, error)
}

// ProbePort returns cached plugin statuses for system healthchecks.
type ProbePort interface {
	ProbeAll(ctx context.Context) map[string]PluginStatus
}
