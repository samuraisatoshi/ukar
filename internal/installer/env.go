package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

const ukarDirName = ".ukar"

// ukarEnvFilePath returns ~/.ukar/env without creating anything — used by
// SetupEnv (which does create it) and by read-only callers like the doctor
// checks (CD-INSTALLER-DOCTOR-HEADLESS-ASSIST) that must never have a
// side effect of creating a fresh, empty env file just by looking for it.
func ukarEnvFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ukarDirName, "env"), nil
}

func SetupEnv(cfg Config) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("home dir: %w", err)
	}

	ukarDir := filepath.Join(home, ukarDirName)
	if err := os.MkdirAll(ukarDir, 0755); err != nil {
		return fmt.Errorf("criar %s: %w", ukarDir, err)
	}

	// Always write secret-free ~/.ukar/ai-providers.yaml when a provider is explicitly chosen.
	if p := strings.ToLower(strings.TrimSpace(cfg.AIProvider)); (p != "" && p != "auto") || len(cfg.RoleOverrides) > 0 {
		if _, err := WriteUserAIProvidersYAML(ukarDir, cfg); err != nil {
			return err
		}
	}

	envFile := filepath.Join(ukarDir, "env")
	if _, err := os.Stat(envFile); os.IsNotExist(err) {
		content := buildEnvFile(cfg)
		if err := os.WriteFile(envFile, []byte(content), 0600); err != nil {
			return fmt.Errorf("criar %s: %w", envFile, err)
		}
	}

	return nil
}

// PatchMissingReasoningModel appends the OLLAMA_REASONING_MODEL pin to an
// existing ~/.ukar/env that predates CD-INSTALLER-OLLAMA-REASONING-LOCAL-DEFAULT,
// without touching anything else already in the file — unlike SetupEnv (which
// only ever writes a brand-new file), this is the surgical-fix path for an
// install that already has one (CD-INSTALLER-DOCTOR-HEADLESS-ASSIST).
func PatchMissingReasoningModel() (string, error) {
	path, err := ukarEnvFilePath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("ler %s: %w", path, err)
	}
	content := string(data)
	if strings.Contains(content, "OLLAMA_REASONING_MODEL=") {
		return i18n.T(i18n.KeyEnvAlreadyPatched), nil
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	// Reconcile with the machine's Ollama tier choice (CD-INSTALL-OLLAMA-TIER-
	// CONFIG): if an ollama.cloud credential sits next to this env file, the
	// host is cloud-first — pin the three cloud GENERATION tiers rather than a
	// local reasoning model that would starve a constrained host. No credential
	// ⇒ keep the local reasoning pin (unchanged legacy behaviour).
	if _, _, credErr := ReadOllamaCloudCredential(filepath.Dir(path)); credErr == nil {
		content += "\n" + i18n.T(i18n.KeyEnvCloudReasoningComment) + "\n" +
			"OLLAMA_SIMPLE_MODEL=gpt-oss:20b-cloud\n" +
			"OLLAMA_REASONING_MODEL=gpt-oss:120b-cloud\n" +
			"OLLAMA_DEDUP_TRIAGE_MODEL=gpt-oss:20b-cloud\n"
	} else {
		content += "\n" + i18n.T(i18n.KeyEnvReasoningModelComment) + "\nOLLAMA_REASONING_MODEL=gpt-oss:20b\n"
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		return "", fmt.Errorf("escrever %s: %w", path, err)
	}
	return fmt.Sprintf(i18n.T(i18n.KeyEnvPatchedTemplate), path), nil
}

// buildEnvFile writes the variables ukar-core actually reads (OLLAMA_URL,
// UKAR_PG_DSN, FILE_BASE_PATH…). Earlier versions wrote UKAR_OLLAMA_URL /
// UKAR_BASE_PATH, names nothing consumes — installs only worked through the
// start-ukar.sh defaults.
//
// cfg.SkipLocalOllama and cfg.OllamaCloudAPIKey (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY)
// branch the Ollama-related lines for a host the hardware advisory flagged as
// degraded; neither field set (the default, non-degraded path) writes exactly
// what this function always wrote before that card.
func buildEnvFile(cfg Config) string {
	pgDSN := defaultPgDSN
	if strings.TrimSpace(cfg.RemotePGDSN) != "" {
		pgDSN = strings.TrimSpace(cfg.RemotePGDSN)
	}

	lines := []string{
		i18n.T(i18n.KeyEnvFileHeaderComment1),
		i18n.T(i18n.KeyEnvFileHeaderComment2),
		"",
		// No UKAR_WORKSPACE_ID (CD-WORKSPACE-GLOBAL-PIN): a session takes the workspace
		// of its start folder; a fixed value here sends every project to one workspace.
		"UKAR_PG_DSN=" + pgDSN,
	}
	if p := strings.ToLower(strings.TrimSpace(cfg.DBProvider)); p != "" && p != "local" {
		lines = append(lines, "UKAR_PG_PROVIDER="+p)
	}
	if d := strings.TrimSpace(cfg.RemotePGDirectDSN); d != "" {
		lines = append(lines, "UKAR_PG_DIRECT_DSN="+d)
	}
	if idx := strings.TrimSpace(cfg.IndexPGDSN); idx != "" {
		lines = append(lines, "UKAR_INDEX_PG_DSN="+idx)
	}

	normAI := strings.ToLower(strings.TrimSpace(cfg.AIProvider))
	switch {
	case normAI != "" && normAI != "auto" && normAI != "ollama":
		// Do NOT write a global UKAR_AI_PROVIDER pin: ai-providers.yaml controls
		// heterogeneous per-role (provider, model) routing.
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			lines = append(lines, "UKAR_AI_PROVIDERS_PATH="+filepath.Join(home, ukarDirName, "ai-providers.yaml"))
		}
		if opt, ok := FindAIProvider(normAI); ok && opt.APIKeyEnv != "" && strings.TrimSpace(cfg.AIAPIKey) != "" {
			lines = append(lines, opt.APIKeyEnv+"="+strings.TrimSpace(cfg.AIAPIKey))
		}
		lines = append(lines, "")
	case cfg.SkipLocalOllama:
		// No OLLAMA_URL at all: every call site that falls back to claude-cli
		// when Ollama is unconfigured picks this up automatically.
	case cfg.OllamaCloudAPIKey != "":
		lines = append(lines, "OLLAMA_URL=http://localhost:11434", "")
		lines = append(lines, i18n.T(i18n.KeyEnvCloudReasoningComment))
		lines = append(lines,
			"OLLAMA_SIMPLE_MODEL=gpt-oss:20b-cloud",
			"OLLAMA_REASONING_MODEL=gpt-oss:120b-cloud",
			"OLLAMA_DEDUP_TRIAGE_MODEL=gpt-oss:20b-cloud",
		)
	default:
		lines = append(lines, "OLLAMA_URL=http://localhost:11434", "")
		lines = append(lines, i18n.T(i18n.KeyEnvReasoningModelComment))
		lines = append(lines, "OLLAMA_REASONING_MODEL=gpt-oss:20b")
	}

	if cfg.UKARDir != "" {
		lines = append(lines, "FILE_BASE_PATH="+cfg.UKARDir)
	}
	lines = append(lines, "")

	result := ""
	for _, l := range lines {
		result += l + "\n"
	}
	return result
}

// ollamaCloudCredFileName matches internal/infra/ollama/client.go's
// cloudCredFile constant — kept as a literal here (not imported) to avoid the
// installer binary depending on the ukar-core server package.
const ollamaCloudCredFileName = "ollama.cloud"

// ReadOllamaCloudCredential reports whether <ukarDir>/ollama.cloud already
// exists with a non-empty API_KEY line — used by the --yes (unattended) path
// to respect a credential a provisioning script or a previous run already
// placed there, instead of always defaulting to SkipLocalOllama on a
// low-resource host (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY). Returns the
// key and an error when absent/unreadable/empty — callers only care whether
// err == nil.
func ReadOllamaCloudCredential(ukarDir string) (apiKey string, fallbackModel string, err error) {
	path := filepath.Join(ukarDir, ollamaCloudCredFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("ler %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "API_KEY="); ok {
			apiKey = strings.Trim(strings.TrimSpace(v), `"'`)
		}
		if v, ok := strings.CutPrefix(line, "FALLBACK_MODEL="); ok {
			fallbackModel = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	if apiKey == "" {
		return "", "", fmt.Errorf("%s: API_KEY ausente ou vazia", path)
	}
	return apiKey, fallbackModel, nil
}

// WriteOllamaCloudCredential writes the "ollama.cloud" dotenv credential file
// ukar-core's Ollama client reads (internal/infra/ollama/client.go,
// loadCloudConfig) into ukarDir, the same directory ukar-core runs from
// (scripts/start-ukar.sh cd's there before launching bin/ukar-core), so the
// client's relative-path default lookup finds it without needing
// UKAR_OLLAMA_CLOUD_FILE. Returns the absolute path written.
func WriteOllamaCloudCredential(ukarDir, apiKey string) (string, error) {
	if strings.TrimSpace(apiKey) == "" {
		return "", fmt.Errorf("ollama cloud api key is empty")
	}
	if ukarDir == "" {
		return "", fmt.Errorf("ukar dir is empty")
	}
	path := filepath.Join(ukarDir, ollamaCloudCredFileName)
	content := "API_KEY=" + strings.TrimSpace(apiKey) + "\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		return "", fmt.Errorf("escrever %s: %w", path, err)
	}
	return path, nil
}
