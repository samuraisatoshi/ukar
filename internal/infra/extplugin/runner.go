package extplugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

const (
	probeTimeout  = 5 * time.Second
	exportTimeout = 15 * time.Second
)

// LookPathFunc resolves an executable name on PATH.
type LookPathFunc func(file string) (string, error)

// ExecRunner implements domain.RunnerPort using direct argv exec calls with a minimal env.
type ExecRunner struct {
	lookPath    LookPathFunc
	useFallback bool
}

// NewExecRunner builds an ExecRunner using lookPath (defaults to workerfactory.ResolveBinary).
func NewExecRunner(lookPath LookPathFunc) *ExecRunner {
	if lookPath == nil {
		return &ExecRunner{lookPath: exec.LookPath, useFallback: true}
	}
	return &ExecRunner{lookPath: lookPath}
}

// Locate finds the plugin binary, validates capabilities/version/features, and computes its SHA-256.
func (r *ExecRunner) Locate(ctx context.Context, desc domain.PluginDescriptor) (domain.Binary, error) {
	path, err := r.resolvePath(desc)
	if err != nil {
		return domain.Binary{}, fmt.Errorf("%w: %w", domain.ErrUnavailable, err)
	}
	caps, err := probeCapabilities(ctx, path)
	if err != nil {
		return domain.Binary{}, fmt.Errorf("%w: probe %s capabilities: %w", domain.ErrUnavailable, path, err)
	}
	if err := validateCapabilities(desc, caps); err != nil {
		return domain.Binary{}, fmt.Errorf("%w: plugin %s at %s rejected: %w", domain.ErrUnavailable, desc.Name, path, err)
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return domain.Binary{}, fmt.Errorf("%w: hash %s: %w", domain.ErrUnavailable, path, err)
	}
	return domain.Binary{Path: path, SHA256: sum, Capabilities: caps}, nil
}

// ProbeStatus reports optional plugin availability without failing core healthchecks.
func (r *ExecRunner) ProbeStatus(ctx context.Context, desc domain.PluginDescriptor) domain.PluginStatus {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	if desc.EnvMCPCmd != "" {
		if cmdSpec := strings.TrimSpace(os.Getenv(desc.EnvMCPCmd)); cmdSpec != "" {
			caps, path, err := probeCapabilitiesMCPStdio(ctx, cmdSpec, desc.CapabilitiesURI)
			return r.statusFromRemoteProbe(desc, "mcp-stdio", path, caps, err, checkedAt)
		}
	}
	bearerToken := resolvePluginBearerToken(desc.EnvAuthToken, desc.EnvAuthTokenFile)
	if desc.EnvUnixSocket != "" {
		if sockPath := strings.TrimSpace(os.Getenv(desc.EnvUnixSocket)); sockPath != "" {
			caps, path, err := probeCapabilitiesUnix(ctx, sockPath, desc.CapabilitiesPath, bearerToken)
			return r.statusFromRemoteProbe(desc, "af-unix", path, caps, err, checkedAt)
		}
	}
	if desc.EnvHTTPURL != "" {
		if httpURL := strings.TrimSpace(os.Getenv(desc.EnvHTTPURL)); httpURL != "" {
			caps, path, err := probeCapabilitiesHTTP(ctx, httpURL, desc.CapabilitiesPath, bearerToken)
			return r.statusFromRemoteProbe(desc, "http", path, caps, err, checkedAt)
		}
	}
	path, err := r.resolvePath(desc)
	if err != nil {
		return decoratePluginStatus(desc, domain.PluginStatus{
			State:       "not_installed",
			MinVersion:  desc.MinVersion,
			Detail:      err.Error(),
			InstallHint: desc.InstallHint,
			CheckedAt:   checkedAt,
		})
	}
	caps, err := probeCapabilities(ctx, path)
	return r.statusFromRemoteProbe(desc, "binary", path, caps, err, checkedAt)
}

func (r *ExecRunner) statusFromRemoteProbe(desc domain.PluginDescriptor, transport, path string, caps domain.Capabilities, err error, checkedAt string) domain.PluginStatus {
	if err != nil {
		return decoratePluginStatus(desc, domain.PluginStatus{
			State:       "error",
			Transport:   transport,
			Path:        path,
			MinVersion:  desc.MinVersion,
			Detail:      err.Error(),
			InstallHint: desc.InstallHint,
			CheckedAt:   checkedAt,
		})
	}
	if vErr := validateCapabilities(desc, caps); vErr != nil {
		return decoratePluginStatus(desc, domain.PluginStatus{
			State:       "outdated",
			Transport:   transport,
			Path:        path,
			Version:     caps.Version,
			MinVersion:  desc.MinVersion,
			Transports:  caps.Transports,
			Features:    caps.Features,
			Detail:      vErr.Error(),
			InstallHint: desc.InstallHint,
			CheckedAt:   checkedAt,
		})
	}
	return decoratePluginStatus(desc, domain.PluginStatus{
		State:      "installed",
		Transport:  transport,
		Path:       path,
		Version:    caps.Version,
		MinVersion: desc.MinVersion,
		Transports: caps.Transports,
		Features:   caps.Features,
		CheckedAt:  checkedAt,
	})
}

// Doctor executes read-only `<binPath> [--repo <repoPath>] doctor` without a shell.
func (r *ExecRunner) Doctor(ctx context.Context, binPath, repoPath string) (domain.DoctorReport, error) {
	if !filepath.IsAbs(binPath) {
		return domain.DoctorReport{}, fmt.Errorf("plugin binary path must be absolute: %q", binPath)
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
		return domain.DoctorReport{}, fmt.Errorf("run plugin doctor: %w", err)
	}
	var report domain.DoctorReport
	if err := json.Unmarshal(out, &report); err != nil {
		return domain.DoctorReport{}, fmt.Errorf("parse plugin doctor output: %w", err)
	}
	return report, nil
}

// Export runs `<binPath> [--repo <repoPath>] export --layout json` and decodes the payload.
func (r *ExecRunner) Export(ctx context.Context, binPath, repoPath string, opts domain.ExportOptions) (domain.ExportPayload, error) {
	if !filepath.IsAbs(binPath) {
		return domain.ExportPayload{}, fmt.Errorf("plugin binary path must be absolute: %q", binPath)
	}
	runCtx, cancel := context.WithTimeout(ctx, exportTimeout)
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
		return domain.ExportPayload{}, fmt.Errorf("run plugin export: %w", err)
	}
	var payload domain.ExportPayload
	if err := json.Unmarshal(out, &payload); err != nil {
		return domain.ExportPayload{}, fmt.Errorf("parse plugin export output: %w", err)
	}
	return payload, nil
}

func (r *ExecRunner) resolvePath(desc domain.PluginDescriptor) (string, error) {
	if desc.EnvBin != "" {
		if envPath := os.Getenv(desc.EnvBin); envPath != "" {
			if !filepath.IsAbs(envPath) {
				return "", fmt.Errorf("%s must be an absolute path: %q", desc.EnvBin, envPath)
			}
			info, err := os.Stat(envPath)
			if err != nil || info.IsDir() {
				return "", fmt.Errorf("%s points to %q which is not a file: %v", desc.EnvBin, envPath, err)
			}
			return envPath, nil
		}
	}
	path, err := r.lookPath(desc.Binary)
	if err != nil && r.useFallback {
		path, err = resolveStandardUserBin(desc.Binary)
	}
	if err != nil {
		return "", fmt.Errorf("plugin binary %q not found on PATH: %w", desc.Binary, err)
	}
	return path, nil
}

func resolveStandardUserBin(name string) (string, error) {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", name))
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return c, nil
		}
	}
	return "", os.ErrNotExist
}

func probeCapabilities(ctx context.Context, path string) (domain.Capabilities, error) {
	runCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, path, "capabilities") //nolint:gosec // direct argv, no shell
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return domain.Capabilities{}, fmt.Errorf("run capabilities: %w", err)
	}
	var caps domain.Capabilities
	if err := json.Unmarshal(out, &caps); err != nil {
		return domain.Capabilities{}, fmt.Errorf("parse capabilities JSON: %w", err)
	}
	return caps, nil
}

func validateCapabilities(desc domain.PluginDescriptor, caps domain.Capabilities) error {
	if caps.Name != desc.Name {
		return fmt.Errorf("unexpected plugin name %q (expected %q)", caps.Name, desc.Name)
	}
	if err := domain.CheckMinVersion(caps.Version, desc.MinVersion); err != nil {
		return err
	}
	for _, feat := range desc.RequiredFeatures {
		if !slices.Contains(caps.Features, feat) {
			return fmt.Errorf("plugin %s %s lacks required feature %q", desc.Name, caps.Version, feat)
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

// CachedProber implements domain.ProbePort with an in-memory TTL cache so
// healthcheck requests never spawn plugin subprocesses on every call.
type CachedProber struct {
	runner      domain.RunnerPort
	descriptors []domain.PluginDescriptor
	ttl         time.Duration
	now         func() time.Time

	mu        sync.Mutex
	cached    map[string]domain.PluginStatus
	expiresAt time.Time
}

// NewCachedProber creates a TTL-cached prober over the configured plugin descriptors.
func NewCachedProber(runner domain.RunnerPort, descriptors []domain.PluginDescriptor, ttl time.Duration) *CachedProber {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	copied := make([]domain.PluginDescriptor, len(descriptors))
	copy(copied, descriptors)
	return &CachedProber{
		runner:      runner,
		descriptors: copied,
		ttl:         ttl,
		now:         time.Now,
	}
}

// ProbeAll returns cached plugin statuses when valid, or refreshes all descriptors.
func (p *CachedProber) ProbeAll(ctx context.Context) map[string]domain.PluginStatus {
	if len(p.descriptors) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.cached != nil && now.Before(p.expiresAt) {
		return cloneStatusMap(p.cached)
	}
	out := make(map[string]domain.PluginStatus, len(p.descriptors))
	for _, desc := range p.descriptors {
		out[desc.Name] = p.runner.ProbeStatus(ctx, desc)
	}
	p.cached = out
	p.expiresAt = now.Add(p.ttl)
	return cloneStatusMap(out)
}

func cloneStatusMap(in map[string]domain.PluginStatus) map[string]domain.PluginStatus {
	out := maps.Clone(in)
	for k, v := range out {
		v.Transports = slices.Clone(v.Transports)
		v.Features = slices.Clone(v.Features)
		out[k] = v
	}
	return out
}
