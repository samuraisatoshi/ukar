package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTargetIncludesCursor + TestTargetIncludesAll (CD-INSTALLER-CURSOR-
// GOVERNANCE-PARITY): "both" keeps its original claude+opencode-only meaning
// — an existing script/flag using "both" must never start writing
// ~/.cursor/mcp.json where it didn't before. "all" is the new value that
// includes every client.
func TestTargetIncludesCursor(t *testing.T) {
	if TargetIncludesCursor("claude") || TargetIncludesCursor("opencode") || TargetIncludesCursor("both") || TargetIncludesCursor("") {
		t.Fatalf("só 'cursor' e 'all' devem incluir o Cursor")
	}
	if !TargetIncludesCursor("cursor") || !TargetIncludesCursor("CURSOR") || !TargetIncludesCursor(" cursor ") {
		t.Fatalf("'cursor' (case/espaço-insensível) deve incluir o Cursor")
	}
	if !TargetIncludesCursor("all") {
		t.Fatalf("'all' deve incluir o Cursor")
	}
}

func TestTargetIncludesAll(t *testing.T) {
	if !TargetIncludesClaude("all") || !TargetIncludesOpencode("all") || !TargetIncludesCursor("all") {
		t.Fatalf("'all' deve incluir claude, opencode E cursor")
	}
	// "both" must NOT gain cursor just because "all" now exists.
	if TargetIncludesCursor("both") {
		t.Fatalf("'both' não deve incluir cursor — seria uma mudança de comportamento silenciosa para instalações existentes")
	}
}

func TestIsValidCLITarget(t *testing.T) {
	for _, valid := range []string{"", "claude", "opencode", "cursor", "both", "all", "CLAUDE", " both "} {
		if !IsValidCLITarget(valid) {
			t.Fatalf("IsValidCLITarget(%q) deveria ser true", valid)
		}
	}
	for _, invalid := range []string{"curosr", "claud", "all-clients", "none"} {
		if IsValidCLITarget(invalid) {
			t.Fatalf("IsValidCLITarget(%q) deveria ser false — um typo não deve passar silenciosamente como 'claude'", invalid)
		}
	}
}

func TestRegisterOpencodePluginSkipsWhenSourceMissing(t *testing.T) {
	setTempHome(t)
	cfg := Config{UKARDir: t.TempDir()} // no .opencode/plugins/ukar.ts in the package
	r := &fakeRunner{available: map[string]bool{}}

	detail, err := RegisterOpencodePlugin(cfg, r)
	if err != nil {
		t.Fatalf("RegisterOpencodePlugin deve pular, não falhar: %v", err)
	}
	if !strings.Contains(detail, "ausente") {
		t.Fatalf("esperava skip explícito, veio: %s", detail)
	}
	if len(r.runs) != 0 {
		t.Fatalf("não deveria ter tentado persistir UKAR_CORE_REPO quando o plugin está ausente: %v", r.runs)
	}
}

// newOpencodePluginPkg builds a minimal package layout containing
// .opencode/plugins/ukar.ts with the given content.
func newOpencodePluginPkg(t *testing.T, content string) string {
	t.Helper()
	pkg := t.TempDir()
	pluginDir := filepath.Join(pkg, ".opencode", "plugins")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "ukar.ts"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestRegisterOpencodePluginCopiesPluginAndPersistsEnv(t *testing.T) {
	home := setTempHome(t)
	pkg := newOpencodePluginPkg(t, "// ukar governance plugin")
	cfg := Config{UKARDir: pkg}
	r := &fakeRunner{available: map[string]bool{}}

	if _, err := RegisterOpencodePlugin(cfg, r); err != nil {
		t.Fatalf("RegisterOpencodePlugin: %v", err)
	}

	installed, err := os.ReadFile(filepath.Join(home, ".config", "opencode", "plugins", "ukar.ts"))
	if err != nil {
		t.Fatalf("plugin não copiado: %v", err)
	}
	if string(installed) != "// ukar governance plugin" {
		t.Fatalf("conteúdo do plugin copiado incorretamente: %s", installed)
	}

	if DetectOS() == OSWindows {
		if len(r.runs) != 1 || !strings.Contains(strings.Join(r.runs[0], " "), "UKAR_CORE_REPO") {
			t.Fatalf("esperava persistência via powershell, runs=%v", r.runs)
		}
		return
	}
	profile := shellProfilePath(home, DetectOS())
	raw, err := os.ReadFile(profile)
	if err != nil {
		t.Fatalf("shell profile não escrito: %v", err)
	}
	if !strings.Contains(string(raw), "export UKAR_CORE_REPO=\""+pkg+"\"") {
		t.Fatalf("UKAR_CORE_REPO não persistido corretamente: %s", raw)
	}
}

// TestRegisterCursorMCPWritesGlobalConfig mirrors
// TestRegisterClaudeMCPWritesGlobalConfig — Cursor's ~/.cursor/mcp.json uses
// the identical {command,args,env} stdio shape, so RegisterCursorMCP shares
// RenderMCPServers and just targets a different path.
func TestRegisterCursorMCPWritesGlobalConfig(t *testing.T) {
	home := setTempHome(t)
	cfg := Config{UKARDir: newPkgDir(t), WorkspaceID: "ws1"}

	if _, err := RegisterCursorMCP(cfg); err != nil {
		t.Fatalf("RegisterCursorMCP: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	if err != nil {
		t.Fatalf("~/.cursor/mcp.json não escrito: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("JSON inválido: %v", err)
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	if servers["ukar-kanban"] == nil {
		t.Fatalf("ukar-kanban ausente em mcpServers: %v", doc)
	}
	if strings.Contains(string(raw), "{{") {
		t.Fatalf("placeholders não substituídos: %s", raw)
	}
}

func TestRegisterCursorMCPPreservesExistingConfig(t *testing.T) {
	home := setTempHome(t)
	existing := `{"mcpServers":{"other":{"command":"x"}},"customKey":true}`
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".cursor", "mcp.json"), []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{UKARDir: newPkgDir(t), WorkspaceID: "ws1"}

	if _, err := RegisterCursorMCP(cfg); err != nil {
		t.Fatalf("RegisterCursorMCP: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	var doc map[string]any
	_ = json.Unmarshal(raw, &doc)
	servers := doc["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["ukar-kanban"] == nil {
		t.Fatalf("merge perdeu entradas: %v", servers)
	}
	if doc["customKey"] != true {
		t.Fatalf("chave custom perdida: %v", doc)
	}
}

// TestRegisterCursorMCPIsIdempotent: running the registration twice must not
// duplicate server entries — merge into the same map key is naturally
// idempotent (unlike the array-based hook lists, which need filterUKAREntries
// to avoid duplication), but this is the actual regression guard for that
// property, not an assumption.
func TestRegisterCursorMCPIsIdempotent(t *testing.T) {
	home := setTempHome(t)
	cfg := Config{UKARDir: newPkgDir(t), WorkspaceID: "ws1"}

	if _, err := RegisterCursorMCP(cfg); err != nil {
		t.Fatalf("1ª execução: %v", err)
	}
	if _, err := RegisterCursorMCP(cfg); err != nil {
		t.Fatalf("2ª execução: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	if err != nil {
		t.Fatalf("~/.cursor/mcp.json não escrito: %v", err)
	}
	if n := strings.Count(string(raw), `"ukar-kanban"`); n != 1 {
		t.Fatalf("esperava 1 entrada ukar-kanban após reinstalar (sem duplicar), veio %d:\n%s", n, raw)
	}
}

func TestRegisterOpencodePluginIsIdempotent(t *testing.T) {
	home := setTempHome(t)
	pkg := newOpencodePluginPkg(t, "// v1")
	cfg := Config{UKARDir: pkg}
	r := &fakeRunner{available: map[string]bool{}}

	if _, err := RegisterOpencodePlugin(cfg, r); err != nil {
		t.Fatalf("1ª execução: %v", err)
	}
	if _, err := RegisterOpencodePlugin(cfg, r); err != nil {
		t.Fatalf("2ª execução: %v", err)
	}

	if DetectOS() == OSWindows {
		if len(r.runs) != 2 {
			t.Fatalf("esperava 2 chamadas powershell (uma por execução), veio %d", len(r.runs))
		}
		return
	}
	profile := shellProfilePath(home, DetectOS())
	raw, err := os.ReadFile(profile)
	if err != nil {
		t.Fatalf("shell profile não escrito: %v", err)
	}
	if n := strings.Count(string(raw), ukarCoreRepoBeginMarker); n != 1 {
		t.Fatalf("esperava 1 bloco UKAR_CORE_REPO após reinstalar (sem duplicar), veio %d:\n%s", n, raw)
	}
}
