package workerfactory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// Prober inspects local CLI binaries, local auth readiness, and OS keyring API keys
// without exposing emails, tokens, or raw keys (ADR-016).
type Prober struct {
	Secrets domain.SecretStorePort
	LookBin func(name string) (string, error)
	// HomeDir overrides os.UserHomeDir for deterministic local auth marker probes in tests.
	HomeDir string
}

// NewProber constructs a Prober with default PATH + standard user-bin resolution.
func NewProber(secrets domain.SecretStorePort) *Prober {
	return &Prober{Secrets: secrets, LookBin: ResolveBinary}
}

// ProbeAll evaluates every built-in factory descriptor.
func (p *Prober) ProbeAll(ctx context.Context) []domain.FactoryStatus {
	descs := DefaultDescriptors()
	out := make([]domain.FactoryStatus, 0, len(descs))
	for _, d := range descs {
		out = append(out, p.ProbeOne(ctx, d))
	}
	return out
}

// ProbeByID evaluates a single factory descriptor by ID.
func (p *Prober) ProbeByID(ctx context.Context, id domain.FactoryID) (domain.FactoryStatus, error) {
	d, ok := FindDescriptor(id)
	if !ok {
		return domain.FactoryStatus{}, domain.ErrFactoryNotFound
	}
	return p.ProbeOne(ctx, d), nil
}

// ProbeOne evaluates a single factory descriptor safely.
func (p *Prober) ProbeOne(ctx context.Context, d domain.FactoryDescriptor) domain.FactoryStatus {
	st := domain.FactoryStatus{
		ID:           d.ID,
		DisplayName:  d.DisplayName,
		SupportsACP:  d.SupportsACP,
		SupportsSDK:  d.SupportsSDK,
		DefaultModel: d.DefaultModel,
	}
	if d.ID == domain.FactoryNative {
		st.State = domain.StateNative
		st.Detail = "host harness subagent (zero external daemon or key required)"
		return st
	}

	look := p.LookBin
	if look == nil {
		look = ResolveBinary
	}
	for _, name := range d.LocalCLIs {
		if path, err := look(name); err == nil {
			st.HasLocalCLI = true
			st.CLIPath = path
			st.LocalAuthReady = checkLocalAuth(ctx, p.homeDir(), p.HomeDir == "", name, path)
			break
		}
	}

	if p.Secrets != nil {
		if key, err := p.Secrets.Get(d.ID); err == nil && strings.TrimSpace(key) != "" {
			st.APIKeyConfigured = true
			st.KeyMasked = shared.MaskedValue
			_, st.KeyFingerprint = domain.MaskFingerprint(key)
		}
	}

	switch {
	case st.HasLocalCLI && st.LocalAuthReady:
		st.State = domain.StateReadyLocalAuth
		st.Detail = "local session authenticated"
	case st.APIKeyConfigured && st.SupportsSDK:
		st.State = domain.StateReadyAPIKey
		st.Detail = "API key stored in OS keyring"
	case st.HasLocalCLI && !st.LocalAuthReady:
		st.State = domain.StateLoginRequired
		st.Detail = "CLI installed; sign in locally or store an API key"
	case st.APIKeyConfigured:
		st.State = domain.StateReadyAPIKey
		st.Detail = "API key stored in OS keyring (install CLI to execute)"
	default:
		st.State = domain.StateCLINotFound
		st.Detail = "install CLI or store an API key"
	}
	return st
}

func (p *Prober) homeDir() string {
	if p.HomeDir != "" {
		return p.HomeDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func hasAnyFile(home string, rels ...string) bool {
	if home == "" {
		return false
	}
	for _, rel := range rels {
		if info, err := os.Stat(filepath.Join(home, rel)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func hasAnyEnv(keys ...string) bool {
	for _, k := range keys {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

// checkLocalAuth performs a fast read-only auth check without printing or retaining PII.
// allowExec is false when Prober.HomeDir is overridden in tests so host CLIs are not invoked.
func checkLocalAuth(ctx context.Context, home string, allowExec bool, name, bin string) bool {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	switch strings.ToLower(name) {
	case "grok":
		// Avoid running `grok whoami` if auth file is present.
		if hasAnyFile(home, filepath.Join(".grok", "auth.json")) {
			return true
		}
		if !allowExec {
			return false
		}
		cmd := exec.CommandContext(cctx, bin, "whoami") //nolint:gosec // resolved local binary
		out, err := cmd.Output()
		return err == nil && strings.Contains(string(out), "Logged in")
	case "agy", "gemini":
		if home != "" {
			for _, rel := range []string{".gemini/oauth_creds.json", ".gemini/antigravity-cli"} {
				if _, serr := os.Stat(filepath.Join(home, rel)); serr == nil {
					return true
				}
			}
		}
		return false
	case "claude":
		return hasAnyEnv("ANTHROPIC_API_KEY") || hasAnyFile(home,
			filepath.Join(".claude", ".credentials.json"),
			filepath.Join(".claude", "credentials.json"),
			".claude.json",
		)
	case "opencode":
		return hasAnyEnv("OPENAI_API_KEY", "ANTHROPIC_API_KEY") || hasAnyFile(home,
			filepath.Join(".local", "share", "opencode", "auth.json"),
			filepath.Join(".config", "opencode", "auth.json"),
		)
	case "codex":
		return hasAnyEnv("OPENAI_API_KEY") || hasAnyFile(home, filepath.Join(".codex", "auth.json"))
	default:
		return false
	}
}
