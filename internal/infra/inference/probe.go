package inference

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// ProviderHealth summarizes readiness of the active configured AI provider.
type ProviderHealth struct {
	ProviderName string
	Kind         string
	Status       string // "ok" | "warn" | "error"
	Detail       string
	LatencyMs    int64
}

// ActiveProviderName returns the effective global provider name from $UKAR_AI_PROVIDER
// or config/ai-providers.yaml default_provider.
func ActiveProviderName() (string, domaininference.ProviderConfig, bool) {
	cfg, err := LoadAIConfig("")
	if err != nil {
		return "", domaininference.ProviderConfig{}, false
	}
	name := strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER"))
	if name == "" || strings.EqualFold(name, "auto") {
		name = strings.TrimSpace(cfg.DefaultProvider)
	}
	if name == "" {
		return "", domaininference.ProviderConfig{}, false
	}
	prov, ok := cfg.Providers[name]
	return name, prov, ok
}

// ProbeActiveProvider checks readiness of the active AI provider without making paid API calls.
func ProbeActiveProvider(ctx context.Context) ProviderHealth {
	cfg, err := LoadAIConfig("")
	if err != nil {
		return ProviderHealth{Status: "error", Detail: fmt.Sprintf("ai config error: %v", err)}
	}
	name := strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER"))
	if name == "" || strings.EqualFold(name, "auto") {
		name = strings.TrimSpace(cfg.DefaultProvider)
	}
	if name == "" {
		return ProviderHealth{Status: "warn", Detail: "no default AI provider configured"}
	}
	prov, ok := cfg.Providers[name]
	if !ok {
		return ProviderHealth{
			ProviderName: name,
			Status:       "warn",
			Detail:       fmt.Sprintf("provider %q not defined in ai-providers.yaml", name),
		}
	}
	return probeProvider(ctx, name, prov)
}

func probeProvider(ctx context.Context, name string, prov domaininference.ProviderConfig) ProviderHealth {
	kind := strings.ToLower(strings.TrimSpace(prov.Kind))
	res := ProviderHealth{ProviderName: name, Kind: kind}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	hc := &http.Client{Timeout: 2 * time.Second}

	switch kind {
	case domaininference.ProviderOllama:
		base := strings.TrimRight(strings.TrimSpace(os.Getenv("OLLAMA_URL")), "/")
		if base == "" {
			base = strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
		}
		if base == "" {
			base = "http://localhost:11434"
		}
		return probeHTTPGet(probeCtx, hc, res, base+"/api/tags", "")

	case domaininference.ProviderOllamaCloud:
		key := resolveOllamaCloudAPIKey(prov.APIKeyEnv)
		if key == "" {
			res.Status = "warn"
			res.Detail = fmt.Sprintf("%s: missing env %s (or ollama.cloud)", name, firstNonEmptyStr(prov.APIKeyEnv, "OLLAMA_API_KEY"))
			return res
		}
		res.Status = "ok"
		res.Detail = fmt.Sprintf("%s (ollama_cloud): API key configured", name)
		return res

	case domaininference.ProviderOpenAICompat:
		if strings.TrimSpace(prov.APIKeyEnv) != "" {
			if strings.TrimSpace(os.Getenv(prov.APIKeyEnv)) == "" {
				res.Status = "warn"
				res.Detail = fmt.Sprintf("%s: missing env %s", name, prov.APIKeyEnv)
				return res
			}
			res.Status = "ok"
			res.Detail = fmt.Sprintf("%s (openai_compat): API key env %s set", name, prov.APIKeyEnv)
			return res
		}
		base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
		if strings.EqualFold(name, "magnitude") {
			if u := strings.TrimRight(strings.TrimSpace(os.Getenv("MAGNITUDE_URL")), "/"); u != "" {
				base = u
			}
		}
		if base == "" {
			res.Status = "warn"
			res.Detail = fmt.Sprintf("%s: missing base_url", name)
			return res
		}
		return probeHTTPGet(probeCtx, hc, res, base+"/models", "")

	case domaininference.ProviderXAIResponses, domaininference.ProviderOpenCodeZen, domaininference.ProviderGeminiAPI:
		keyEnv := strings.TrimSpace(prov.APIKeyEnv)
		if keyEnv == "" {
			res.Status = "warn"
			res.Detail = fmt.Sprintf("%s (%s): missing api_key_env", name, kind)
			return res
		}
		if strings.TrimSpace(os.Getenv(keyEnv)) == "" {
			res.Status = "warn"
			res.Detail = fmt.Sprintf("%s (%s): env %s is not set", name, kind, keyEnv)
			return res
		}
		res.Status = "ok"
		res.Detail = fmt.Sprintf("%s (%s): API key env %s set", name, kind, keyEnv)
		return res

	case domaininference.ProviderCLIHeadless:
		binPath, err := resolveCLIBinary(prov.Command)
		if err != nil {
			res.Status = "warn"
			res.Detail = fmt.Sprintf("%s (cli_headless): command %q not found on PATH", name, prov.Command)
			return res
		}
		res.Status = "ok"
		res.Detail = fmt.Sprintf("%s (cli_headless): %s", name, binPath)
		return res

	default:
		res.Status = "warn"
		res.Detail = fmt.Sprintf("%s: unsupported kind %q", name, kind)
		return res
	}
}

func probeHTTPGet(ctx context.Context, hc *http.Client, res ProviderHealth, url, bearer string) ProviderHealth {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		res.Status = "error"
		res.Detail = err.Error()
		return res
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := hc.Do(req)
	if err != nil {
		res.Status = "warn"
		res.Detail = fmt.Sprintf("%s unreachable: %v", res.ProviderName, err)
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		res.Status = "warn"
		res.Detail = fmt.Sprintf("%s returned HTTP %d", res.ProviderName, resp.StatusCode)
		return res
	}
	res.Status = "ok"
	res.LatencyMs = time.Since(start).Milliseconds()
	res.Detail = fmt.Sprintf("%s (%s): reachable", res.ProviderName, res.Kind)
	return res
}

func activeProviderNames(cfg domaininference.AIConfig) []string {
	seen := map[string]bool{}
	names := []string{}
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if envP := strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")); envP != "" && !strings.EqualFold(envP, "auto") {
		add(envP)
	} else {
		add(cfg.DefaultProvider)
		for _, role := range CanonicalRoles() {
			if rc, ok := cfg.Roles[role]; ok {
				add(rc.Provider)
			}
		}
	}
	return names
}

// UsesLocalOllama reports whether default_provider or any configured role resolves
// to a local (no api_key_env) Ollama provider.
func UsesLocalOllama() bool {
	cfg, err := LoadAIConfig("")
	if err != nil {
		return false
	}
	for _, name := range activeProviderNames(cfg) {
		if prov, ok := cfg.Providers[name]; ok {
			if strings.EqualFold(strings.TrimSpace(prov.Kind), domaininference.ProviderOllama) && strings.TrimSpace(prov.APIKeyEnv) == "" {
				return true
			}
		}
	}
	return false
}

// ProbeAllActiveProviders checks readiness for every distinct provider referenced
// by roles.* and default_provider without making paid API calls.
func ProbeAllActiveProviders(ctx context.Context) ProviderHealth {
	cfg, err := LoadAIConfig("")
	if err != nil {
		return ProviderHealth{Status: "error", Detail: fmt.Sprintf("ai config error: %v", err)}
	}
	names := activeProviderNames(cfg)
	if len(names) == 0 {
		return ProviderHealth{Status: "warn", Detail: "no AI provider configured"}
	}
	if len(names) == 1 {
		return ProbeActiveProvider(ctx)
	}
	overall := "ok"
	parts := make([]string, 0, len(names))
	for _, name := range names {
		prov, ok := cfg.Providers[name]
		if !ok {
			overall = "warn"
			parts = append(parts, fmt.Sprintf("%s=missing", name))
			continue
		}
		h := probeProvider(ctx, name, prov)
		if h.Status == "error" {
			overall = "error"
		} else if h.Status == "warn" && overall == "ok" {
			overall = "warn"
		}
		parts = append(parts, fmt.Sprintf("%s=%s", name, h.Status))
	}
	return ProviderHealth{
		ProviderName: strings.Join(names, ","),
		Kind:         "multi",
		Status:       overall,
		Detail:       strings.Join(parts, ", "),
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

