package prompts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/prompts"
)

// TestDefaultRegistry_Get verifies the embedded DefaultRegistry loads the
// canonical reflexion/producer prompt with its declared vars.
func TestDefaultRegistry_Get(t *testing.T) {
	def, err := prompts.DefaultRegistry.Get("reflexion/producer")
	if err != nil {
		t.Fatalf("Get(reflexion/producer): %v", err)
	}
	if def.Key != "reflexion/producer" {
		t.Errorf("Key = %q, want reflexion/producer", def.Key)
	}
	if def.System == "" {
		t.Error("System is empty, want loaded prompt text")
	}
	if !strings.Contains(def.System, "{{.Question}}") {
		t.Errorf("System does not contain {{.Question}} template:\n%s", def.System)
	}
}

// TestRegistry_Get_NotFound verifies an unregistered key returns an error.
func TestRegistry_Get_NotFound(t *testing.T) {
	_, err := prompts.DefaultRegistry.Get("does/not-exist")
	if err == nil {
		t.Fatal("Get(does/not-exist) = nil error, want not-found error")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error = %q, want it to mention \"not found\"", err.Error())
	}
}

// TestRegistry_Render_AppliesVars verifies Render substitutes template vars.
func TestRegistry_Render_AppliesVars(t *testing.T) {
	rendered, err := prompts.DefaultRegistry.Render("reflexion/producer", map[string]any{
		"Question": "Why is the sky blue?",
		"Context":  "atmospheric scattering",
	})
	if err != nil {
		t.Fatalf("Render(reflexion/producer): %v", err)
	}
	if !strings.Contains(rendered.System, "Why is the sky blue?") {
		t.Errorf("rendered System missing Question substitution:\n%s", rendered.System)
	}
	if !strings.Contains(rendered.System, "atmospheric scattering") {
		t.Errorf("rendered System missing Context substitution:\n%s", rendered.System)
	}
	if strings.Contains(rendered.System, "{{.Question}}") {
		t.Errorf("rendered System still contains unresolved template:\n%s", rendered.System)
	}
}

// TestParsePromptFile_SystemAndUser verifies that a "---" delimiter splits a
// prompt file into separate system and user sections (exercised via Get over a
// PROMPTS_DIR filesystem registry).
func TestParsePromptFile_SystemAndUser(t *testing.T) {
	dir := writeTempRegistry(t, "SYSTEM: you are a bot\n---\nUSER: {{.Ask}}\n")

	t.Setenv("PROMPTS_DIR", dir)
	reg, err := prompts.Load()
	if err != nil {
		t.Fatalf("Load(PROMPTS_DIR=%s): %v", dir, err)
	}

	def, err := reg.Get("test/split")
	if err != nil {
		t.Fatalf("Get(test/split): %v", err)
	}
	if def.System != "you are a bot" {
		t.Errorf("System = %q, want %q", def.System, "you are a bot")
	}
	if def.User != "{{.Ask}}" {
		t.Errorf("User = %q, want %q", def.User, "{{.Ask}}")
	}
}

// TestParsePromptFile_OnlySystem verifies a file without a "---" delimiter is
// loaded entirely as the system prompt, leaving user empty.
func TestParsePromptFile_OnlySystem(t *testing.T) {
	dir := writeTempRegistry(t, "you are the whole prompt\nsecond line\n")

	t.Setenv("PROMPTS_DIR", dir)
	reg, err := prompts.Load()
	if err != nil {
		t.Fatalf("Load(PROMPTS_DIR=%s): %v", dir, err)
	}

	def, err := reg.Get("test/split")
	if err != nil {
		t.Fatalf("Get(test/split): %v", err)
	}
	if def.System != "you are the whole prompt\nsecond line" {
		t.Errorf("System = %q, want full content", def.System)
	}
	if def.User != "" {
		t.Errorf("User = %q, want empty", def.User)
	}
}

// TestRegistry_PROMPTS_DIR verifies Load() reads from the filesystem override
// instead of the embedded FS when PROMPTS_DIR is set.
func TestRegistry_PROMPTS_DIR(t *testing.T) {
	dir := writeTempRegistry(t, "filesystem override prompt for {{.Name}}\n")

	t.Setenv("PROMPTS_DIR", dir)
	reg, err := prompts.Load()
	if err != nil {
		t.Fatalf("Load(PROMPTS_DIR=%s): %v", dir, err)
	}

	rendered, err := reg.Render("test/split", map[string]any{"Name": "dev"})
	if err != nil {
		t.Fatalf("Render(test/split): %v", err)
	}
	if !strings.Contains(rendered.System, "filesystem override prompt for dev") {
		t.Errorf("did not load from PROMPTS_DIR override:\n%s", rendered.System)
	}
}

// writeTempRegistry creates a temp dir holding a registry.yaml pointing at a
// single "test/split" prompt whose file contains promptBody, and returns the
// dir for use as PROMPTS_DIR. Uses only the native filesystem (test setup).
func writeTempRegistry(t *testing.T, promptBody string) string {
	t.Helper()
	dir := t.TempDir()

	registryYAML := "prompts:\n" +
		"  - key: test/split\n" +
		"    description: \"temp test prompt\"\n" +
		"    path: split.prompt\n" +
		"    vars: [Ask, Name]\n"

	if err := os.WriteFile(filepath.Join(dir, "registry.yaml"), []byte(registryYAML), 0o600); err != nil {
		t.Fatalf("write registry.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "split.prompt"), []byte(promptBody), 0o600); err != nil {
		t.Fatalf("write split.prompt: %v", err)
	}
	return dir
}
