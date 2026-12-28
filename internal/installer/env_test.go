package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildEnvFile_DefaultPinsLocalReasoningModel(t *testing.T) {
	content := buildEnvFile(Config{WorkspaceID: "default"})
	if !strings.Contains(content, "OLLAMA_URL=http://localhost:11434") {
		t.Error("default path must set OLLAMA_URL")
	}
	if !strings.Contains(content, "OLLAMA_REASONING_MODEL=gpt-oss:20b\n") {
		t.Error("default path must pin the local reasoning model")
	}
	// KeyEnvReasoningModelComment itself explains that the binary's own
	// default points at Ollama Cloud (why this pin exists) — that mention is
	// expected prose, not a sign the pin itself went to the cloud model.
}

func TestBuildEnvFile_OllamaCloudPinsCloudReasoningModel(t *testing.T) {
	content := buildEnvFile(Config{WorkspaceID: "default", OllamaCloudAPIKey: "sk-test"})
	if !strings.Contains(content, "OLLAMA_URL=http://localhost:11434") {
		t.Error("cloud path still needs local Ollama for embeddings/llama3.2")
	}
	// Cloud path pins all three GENERATION tiers to -cloud models: simple and
	// dedup-triage on 20b, reasoning on the larger 120b (CD-INSTALL-OLLAMA-TIER-CONFIG).
	for _, want := range []string{
		"OLLAMA_SIMPLE_MODEL=gpt-oss:20b-cloud\n",
		"OLLAMA_REASONING_MODEL=gpt-oss:120b-cloud\n",
		"OLLAMA_DEDUP_TRIAGE_MODEL=gpt-oss:20b-cloud\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("cloud path must contain %q", want)
		}
	}
	if strings.Contains(content, "sk-test") {
		t.Error("the API key itself must never be written into ~/.ukar/env")
	}
}

func TestBuildEnvFile_SkipLocalOllamaOmitsOllamaEntirely(t *testing.T) {
	content := buildEnvFile(Config{WorkspaceID: "default", SkipLocalOllama: true})
	if strings.Contains(content, "OLLAMA_URL=") {
		t.Error("skip-local path must not set OLLAMA_URL — callers rely on its absence to fall back to claude-cli")
	}
	if strings.Contains(content, "OLLAMA_REASONING_MODEL=") {
		t.Error("skip-local path must not pin any reasoning model")
	}
}

func TestWriteOllamaCloudCredential_WritesExpectedFormat(t *testing.T) {
	dir := t.TempDir()
	path, err := WriteOllamaCloudCredential(dir, "  sk-abc123  ")
	if err != nil {
		t.Fatalf("WriteOllamaCloudCredential: %v", err)
	}
	wantPath := filepath.Join(dir, "ollama.cloud")
	if path != wantPath {
		t.Errorf("path = %q, want %q", path, wantPath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "API_KEY=sk-abc123\n" {
		t.Errorf("content = %q, want trimmed API_KEY line", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("perms = %v, want 0600 (credential file)", info.Mode().Perm())
	}
}

func TestWriteOllamaCloudCredential_RejectsEmptyKey(t *testing.T) {
	if _, err := WriteOllamaCloudCredential(t.TempDir(), "   "); err == nil {
		t.Fatal("expected an error for a blank API key")
	}
}

// patchTestHome points os.UserHomeDir at a temp dir and seeds ~/.ukar/env
// (without any reasoning pin), returning the ukar dir so the caller can place an
// ollama.cloud credential or not.
func patchTestHome(t *testing.T) (ukarDir, envPath string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	ukarDir = filepath.Join(home, ".ukar")
	if err := os.MkdirAll(ukarDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	envPath = filepath.Join(ukarDir, "env")
	if err := os.WriteFile(envPath, []byte("UKAR_WORKSPACE_ID=default\nOLLAMA_URL=http://localhost:11434\n"), 0o600); err != nil {
		t.Fatalf("seed env: %v", err)
	}
	return ukarDir, envPath
}

func TestPatchMissingReasoningModel_CloudWhenCredentialPresent(t *testing.T) {
	ukarDir, envPath := patchTestHome(t)
	if _, err := WriteOllamaCloudCredential(ukarDir, "sk-test"); err != nil {
		t.Fatalf("write cred: %v", err)
	}
	if _, err := PatchMissingReasoningModel(); err != nil {
		t.Fatalf("patch: %v", err)
	}
	data, _ := os.ReadFile(envPath)
	content := string(data)
	for _, want := range []string{
		"OLLAMA_SIMPLE_MODEL=gpt-oss:20b-cloud\n",
		"OLLAMA_REASONING_MODEL=gpt-oss:120b-cloud\n",
		"OLLAMA_DEDUP_TRIAGE_MODEL=gpt-oss:20b-cloud\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("with credential, patch must write %q; got:\n%s", want, content)
		}
	}
}

func TestPatchMissingReasoningModel_LocalWhenNoCredential(t *testing.T) {
	_, envPath := patchTestHome(t)
	if _, err := PatchMissingReasoningModel(); err != nil {
		t.Fatalf("patch: %v", err)
	}
	data, _ := os.ReadFile(envPath)
	content := string(data)
	if !strings.Contains(content, "OLLAMA_REASONING_MODEL=gpt-oss:20b\n") {
		t.Errorf("without credential, patch must pin the local reasoning model; got:\n%s", content)
	}
	// No -cloud MODEL assignment (the comment text may mention the cloud default;
	// assert on the assignment lines, not an incidental substring).
	for _, bad := range []string{
		"OLLAMA_SIMPLE_MODEL=", "OLLAMA_DEDUP_TRIAGE_MODEL=",
		"OLLAMA_REASONING_MODEL=gpt-oss:120b-cloud", "OLLAMA_REASONING_MODEL=gpt-oss:20b-cloud",
	} {
		if strings.Contains(content, bad) {
			t.Errorf("without credential, patch must not write %q; got:\n%s", bad, content)
		}
	}
}

func TestBuildEnvFile_NonOllamaProviderOmitsOllamaURL(t *testing.T) {
	home := setTempHome(t)
	content := buildEnvFile(Config{
		WorkspaceID: "default",
		AIProvider:  "opencode-api",
		AIAPIKey:    "oc-secret-val",
	})
	if strings.Contains(content, "OLLAMA_URL=") {
		t.Fatalf("non-Ollama provider must not write OLLAMA_URL; got:\n%s", content)
	}
	if strings.Contains(content, "UKAR_AI_PROVIDER=") {
		t.Fatalf("must not write global UKAR_AI_PROVIDER pin; got:\n%s", content)
	}
	for _, want := range []string{
		"UKAR_AI_PROVIDERS_PATH=" + filepath.Join(home, ".ukar", "ai-providers.yaml") + "\n",
		"OPENCODE_API_KEY=oc-secret-val\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("expected %q in env file; got:\n%s", want, content)
		}
	}
}
