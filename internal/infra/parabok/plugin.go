package parabok

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

// ErrUnavailable wraps all missing, outdated, or broken Parabok binary errors (HTTP 424).
var ErrUnavailable = errors.New("parabok plugin unavailable")

const probeTimeout = 5 * time.Second

var requiredFeatures = []string{"multi_workspace_roots", "refs", "export"}

// LookPathFunc resolves an executable name on PATH.
type LookPathFunc func(file string) (string, error)

// Capabilities mirrors the JSON returned by `parabok capabilities`.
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

// Binary is a located, version-checked Parabok executable.
type Binary struct {
	Path         string
	SHA256       string
	Capabilities Capabilities
}

// PluginStatus summarizes Parabok availability for healthcheck without failing core health.
type PluginStatus struct {
	State       string   `json:"state"` // "installed" | "outdated" | "not_installed" | "error"
	Path        string   `json:"path,omitempty"`
	Version     string   `json:"version,omitempty"`
	MinVersion  string   `json:"min_version"`
	Transports  []string `json:"transports,omitempty"`
	Features    []string `json:"features,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	InstallHint string   `json:"install_hint,omitempty"`
}

// DoctorCheck is one check entry from `parabok doctor`.
type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// DoctorReport mirrors the JSON returned by `parabok doctor`.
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

// ExportFrontier is a frontier entry in `parabok export`.
type ExportFrontier struct {
	Campaign  string             `json:"campaign"`
	Variant   string             `json:"variant"`
	Claim     string             `json:"claim"`
	Metrics   map[string]float64 `json:"metrics"`
	CreatedAt int64              `json:"created_at"`
	Refs      []RefTag           `json:"refs"`
}

// ExportRejection is a rejection entry in `parabok export`.
type ExportRejection struct {
	Campaign  string   `json:"campaign"`
	Variant   string   `json:"variant"`
	Claim     string   `json:"claim"`
	Reason    string   `json:"reason"`
	CreatedAt int64    `json:"created_at"`
	Refs      []RefTag `json:"refs"`
}

// ExportPromotion is a promotion entry in `parabok export`.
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

// ExportSpend is a token spend entry in `parabok export`.
type ExportSpend struct {
	Campaign  string   `json:"campaign"`
	ID        int64    `json:"id"`
	Agent     string   `json:"agent"`
	Tokens    uint64   `json:"tokens"`
	Note      string   `json:"note"`
	CreatedAt int64    `json:"created_at"`
	Refs      []RefTag `json:"refs"`
}

// ExportPayload mirrors the JSON returned by `parabok export`.
type ExportPayload struct {
	SchemaVersion int               `json:"schema_version"`
	Repo          string            `json:"repo"`
	Campaigns     []string          `json:"campaigns"`
	Frontier      []ExportFrontier  `json:"frontier"`
	Rejections    []ExportRejection `json:"rejections"`
	Promotions    []ExportPromotion `json:"promotions"`
	Spends        []ExportSpend     `json:"spends"`
}

// ExportOptions filters a `parabok export` invocation.
type ExportOptions struct {
	Campaign string
	Include  string // all | frontier | rejections | promotions | spends
	Since    string // Unix ms or UTC ISO-8601
	Refs     []string
}

// Locate finds the parabok binary, verifies its semver and features, and hashes it.
func Locate(ctx context.Context, envBin string, lookPath LookPathFunc, minVersion string) (Binary, error) {
	bin, err := locate(ctx, envBin, lookPath, minVersion)
	if err != nil {
		return Binary{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return bin, nil
}

// ProbeStatus reports optional Parabok plugin availability without failing healthcheck.
func ProbeStatus(ctx context.Context, envBin string, lookPath LookPathFunc) PluginStatus {
	path, err := resolvePath(envBin, lookPath)
	if err != nil {
		return PluginStatus{
			State:       "not_installed",
			MinVersion:  MinVersion,
			Detail:      err.Error(),
			InstallHint: InstallHint,
		}
	}
	caps, err := probeCapabilities(ctx, path)
	if err != nil {
		return PluginStatus{
			State:       "outdated",
			Path:        path,
			MinVersion:  MinVersion,
			Detail:      err.Error(),
			InstallHint: InstallHint,
		}
	}
	if err := validateCapabilities(caps, MinVersion); err != nil {
		return PluginStatus{
			State:       "outdated",
			Path:        path,
			Version:     caps.Version,
			MinVersion:  MinVersion,
			Transports:  caps.Transports,
			Features:    caps.Features,
			Detail:      err.Error(),
			InstallHint: InstallHint,
		}
	}
	return PluginStatus{
		State:      "installed",
		Path:       path,
		Version:    caps.Version,
		MinVersion: MinVersion,
		Transports: caps.Transports,
		Features:   caps.Features,
	}
}

// Doctor executes read-only `parabok --repo <repoPath> doctor` without a shell.
func Doctor(ctx context.Context, binPath, repoPath string) (DoctorReport, error) {
	if !filepath.IsAbs(binPath) {
		return DoctorReport{}, fmt.Errorf("parabok binary path must be absolute: %q", binPath)
	}
	runCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	args := []string{"doctor"}
	if repoPath != "" {
		args = []string{"--repo", repoPath, "doctor"}
	}
	cmd := exec.CommandContext(runCtx, binPath, args...) //nolint:gosec // direct argv, no shell
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return DoctorReport{}, fmt.Errorf("run parabok doctor: %w", err)
	}
	var report DoctorReport
	if err := json.Unmarshal(out, &report); err != nil {
		return DoctorReport{}, fmt.Errorf("parse parabok doctor output: %w", err)
	}
	return report, nil
}

// Export runs `parabok --repo <repoPath> export` and decodes its JSON snapshot.
func Export(ctx context.Context, binPath, repoPath string, opts ExportOptions) (ExportPayload, error) {
	if !filepath.IsAbs(binPath) {
		return ExportPayload{}, fmt.Errorf("parabok binary path must be absolute: %q", binPath)
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := make([]string, 0, 12)
	if repoPath != "" {
		args = append(args, "--repo", repoPath)
	}
	args = append(args, "export", "--layout", "json")
	if opts.Campaign != "" {
		args = append(args, "--campaign", opts.Campaign)
	}
	if opts.Include != "" {
		args = append(args, "--include", opts.Include)
	}
	if opts.Since != "" {
		args = append(args, "--since", opts.Since)
	}
	for _, ref := range opts.Refs {
		args = append(args, "--ref", ref)
	}
	cmd := exec.CommandContext(runCtx, binPath, args...) //nolint:gosec // direct argv, no shell
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return ExportPayload{}, fmt.Errorf("run parabok export: %w", err)
	}
	var payload ExportPayload
	if err := json.Unmarshal(out, &payload); err != nil {
		return ExportPayload{}, fmt.Errorf("parse parabok export output: %w", err)
	}
	return payload, nil
}

func locate(ctx context.Context, envBin string, lookPath LookPathFunc, minVersion string) (Binary, error) {
	path, err := resolvePath(envBin, lookPath)
	if err != nil {
		return Binary{}, err
	}
	caps, err := probeCapabilities(ctx, path)
	if err != nil {
		return Binary{}, fmt.Errorf("probe %s capabilities: %w: %s", path, err, InstallHint)
	}
	if err := validateCapabilities(caps, minVersion); err != nil {
		return Binary{}, fmt.Errorf("parabok at %s not accepted: %w: %s", path, err, InstallHint)
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return Binary{}, fmt.Errorf("hash parabok binary %s: %w", path, err)
	}
	return Binary{Path: path, SHA256: sum, Capabilities: caps}, nil
}

func resolvePath(envBin string, lookPath LookPathFunc) (string, error) {
	if envBin != "" {
		if !filepath.IsAbs(envBin) {
			return "", fmt.Errorf("%s must be an absolute path: %q", EnvBin, envBin)
		}
		info, err := os.Stat(envBin)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("%s points to %q which is not a file: %v", EnvBin, envBin, err)
		}
		return envBin, nil
	}
	path, err := lookPath("parabok")
	if err != nil {
		return "", fmt.Errorf("parabok binary not found on PATH: %w: %s", err, InstallHint)
	}
	return path, nil
}

func probeCapabilities(ctx context.Context, path string) (Capabilities, error) {
	runCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, path, "capabilities") //nolint:gosec // direct argv, no shell
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return Capabilities{}, fmt.Errorf("run capabilities: %w", err)
	}
	var caps Capabilities
	if err := json.Unmarshal(out, &caps); err != nil {
		return Capabilities{}, fmt.Errorf("parse capabilities JSON: %w", err)
	}
	return caps, nil
}

func validateCapabilities(caps Capabilities, minVersion string) error {
	if caps.Name != "parabok" {
		return fmt.Errorf("unexpected binary name %q (expected parabok)", caps.Name)
	}
	if err := checkMinVersion(caps.Version, minVersion); err != nil {
		return err
	}
	for _, feat := range requiredFeatures {
		if !slices.Contains(caps.Features, feat) {
			return fmt.Errorf("parabok %s lacks required feature %q", caps.Version, feat)
		}
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cleanEnv() []string {
	env := make([]string, 0, 4)
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
