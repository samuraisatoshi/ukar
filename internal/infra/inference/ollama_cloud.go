package inference

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

const defaultOllamaCloudBaseURL = "https://ollama.com"

// OllamaCloudInference calls Ollama Cloud's native /api/chat endpoint with Bearer auth.
// No local Ollama daemon is required.
type OllamaCloudInference struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	noThink      bool
	timeout      time.Duration
}

var _ domaininference.LocalInference = (*OllamaCloudInference)(nil)

// NewOllamaCloudInference creates a native Ollama Cloud chat adapter.
func NewOllamaCloudInference(providerName string, prov domaininference.ProviderConfig, model string, noThink bool) *OllamaCloudInference {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultOllamaCloudBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "OLLAMA_API_KEY"
	}
	timeout := 180 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &OllamaCloudInference{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		model:        strings.TrimSpace(model),
		noThink:      noThink,
		timeout:      timeout,
	}
}

func resolveOllamaCloudAPIKey(envName string) string {
	if envName != "" {
		if k := strings.TrimSpace(os.Getenv(envName)); k != "" {
			return k
		}
	}
	if k := strings.TrimSpace(os.Getenv("OLLAMA_API_KEY")); k != "" {
		return k
	}
	// Backwards-compatible fallback to ollama.cloud dotenv file if present.
	candidates := []string{}
	if p := strings.TrimSpace(os.Getenv("UKAR_OLLAMA_CLOUD_FILE")); p != "" {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "ollama.cloud")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".ukar", "ollama.cloud"))
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if v, ok := strings.CutPrefix(line, "API_KEY="); ok {
				if key := strings.Trim(strings.TrimSpace(v), `"'`); key != "" {
					return key
				}
			}
		}
	}
	return ""
}

func (c *OllamaCloudInference) Complete(ctx context.Context, req domaininference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", domaininference.ErrEmptyInput
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = c.model
	}
	if model == "" {
		return "", fmt.Errorf("%w: provider %q has no model", domaininference.ErrNotConfigured, c.providerName)
	}
	apiKey := resolveOllamaCloudAPIKey(c.apiKeyEnv)
	if apiKey == "" {
		return "", fmt.Errorf("%w: provider %q requires env %s (or ollama.cloud file)", domaininference.ErrNotConfigured, c.providerName, c.apiKeyEnv)
	}
	client := ollamainfra.NewClientWithAuth(c.baseURL, apiKey, c.timeout)
	// Strip legacy "-cloud" suffix when calling ollama.com directly.
	model = strings.TrimSuffix(model, "-cloud")
	return client.Chat(ctx, model, req.System, req.Prompt, nil, c.noThink)
}

// OllamaCloudEmbedder implements domaininference.Embedder against Ollama Cloud /api/embed.
type OllamaCloudEmbedder struct {
	providerName string
	baseURL      string
	apiKeyEnv    string
	model        string
	timeout      time.Duration
}

var _ domaininference.Embedder = (*OllamaCloudEmbedder)(nil)

// NewOllamaCloudEmbedder creates a native Ollama Cloud embedder.
func NewOllamaCloudEmbedder(providerName string, prov domaininference.ProviderConfig, model string) *OllamaCloudEmbedder {
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	if base == "" {
		base = defaultOllamaCloudBaseURL
	}
	keyEnv := strings.TrimSpace(prov.APIKeyEnv)
	if keyEnv == "" {
		keyEnv = "OLLAMA_API_KEY"
	}
	timeout := 120 * time.Second
	if prov.TimeoutSec > 0 {
		timeout = time.Duration(prov.TimeoutSec) * time.Second
	}
	return &OllamaCloudEmbedder{
		providerName: providerName,
		baseURL:      base,
		apiKeyEnv:    keyEnv,
		model:        strings.TrimSpace(model),
		timeout:      timeout,
	}
}

func (e *OllamaCloudEmbedder) Dimensions() int { return 768 }

func (e *OllamaCloudEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	apiKey := resolveOllamaCloudAPIKey(e.apiKeyEnv)
	if apiKey == "" {
		return nil, fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, e.providerName, e.apiKeyEnv)
	}
	client := ollamainfra.NewClientWithAuth(e.baseURL, apiKey, e.timeout)
	emb := ollamainfra.NewEmbedderForModel(client, strings.TrimSuffix(e.model, "-cloud"))
	return emb.Embed(ctx, text)
}

func (e *OllamaCloudEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	apiKey := resolveOllamaCloudAPIKey(e.apiKeyEnv)
	if apiKey == "" {
		return nil, fmt.Errorf("%w: provider %q requires env %s", domaininference.ErrNotConfigured, e.providerName, e.apiKeyEnv)
	}
	client := ollamainfra.NewClientWithAuth(e.baseURL, apiKey, e.timeout)
	emb := ollamainfra.NewEmbedderForModel(client, strings.TrimSuffix(e.model, "-cloud"))
	return emb.EmbedBatch(ctx, texts)
}

