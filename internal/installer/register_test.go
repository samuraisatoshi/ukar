package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeRunner satisfies Runner without touching the host.
type fakeRunner struct {
	available map[string]bool
	runs      [][]string
	runOut    string
	runErr    error
	// onRun, if set, fires synchronously inside Run — lets a test observe
	// process state (e.g. os.Getenv) at the exact moment a command would
	// have executed, before any caller-side defer unwinds it.
	onRun func(name string, args []string)
}

func (f *fakeRunner) Run(name string, args ...string) (string, error) {
	f.runs = append(f.runs, append([]string{name}, args...))
	if f.onRun != nil {
		f.onRun(name, args)
	}
	return f.runOut, f.runErr
}

func (f *fakeRunner) LookPath(name string) bool { return f.available[name] }

// setTempHome points HOME (and USERPROFILE on Windows) at a temp dir so
// registration writes never touch the real user profile.
func setTempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	}
	return home
}

// newPkgDir builds a minimal unpacked-package layout with the MCP template.
func newPkgDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	tpl := `{"mcpServers":{"ukar-kanban":{"command":"node","args":["{{UKAR_DIR}}/mcp/ukar-kanban.js"],"env":{"UKAR_CORE_URL":"http://127.0.0.1:6583"}}}}`
	if err := os.WriteFile(filepath.Join(dir, "config", "mcp.json.template"), []byte(tpl), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRegisterClaudeMCPWritesGlobalConfig(t *testing.T) {
	home := setTempHome(t)
	cfg := Config{UKARDir: newPkgDir(t), WorkspaceID: "ws1"}

	if _, err := RegisterClaudeMCP(cfg); err != nil {
		t.Fatalf("RegisterClaudeMCP: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatalf("~/.claude.json não escrito: %v", err)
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

// TestRealMCPTemplateDoesNotHardcodeWorkspaceID is the CD-MCP-HARDCODED-
// WORKSPACE-ENV regression: the actual shipped template (not the synthetic
// fixture above) must never bake a workspace id into any server's env — a
// fixed UKAR_WORKSPACE_ID there would permanently override the MCP client's
// cwd-based resolution and any later shell-level override, exactly the bug
// that made a real install unable to ever work on a second workspace.
func TestRealMCPTemplateDoesNotHardcodeWorkspaceID(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "mcp.json.template"))
	if err != nil {
		t.Fatalf("read real template: %v", err)
	}
	if strings.Contains(string(raw), "WORKSPACE_ID") {
		t.Fatalf("config/mcp.json.template must not reference WORKSPACE_ID in any form: %s", raw)
	}

	home := setTempHome(t)
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	cfg := Config{UKARDir: repoRoot, WorkspaceID: "ws1"}
	if _, err := RegisterClaudeMCP(cfg); err != nil {
		t.Fatalf("RegisterClaudeMCP: %v", err)
	}
	rendered, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatalf("~/.claude.json não escrito: %v", err)
	}
	if strings.Contains(string(rendered), "UKAR_WORKSPACE_ID") {
		t.Fatalf("rendered ~/.claude.json must not contain UKAR_WORKSPACE_ID: %s", rendered)
	}
}

func TestRegisterClaudeMCPPreservesExistingConfig(t *testing.T) {
	home := setTempHome(t)
	existing := `{"mcpServers":{"other":{"command":"x"}},"customKey":true}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{UKARDir: newPkgDir(t), WorkspaceID: "ws1"}

	if _, err := RegisterClaudeMCP(cfg); err != nil {
		t.Fatalf("RegisterClaudeMCP: %v", err)
	}

	raw, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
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

func TestRegisterClaudeHooksSkipsMissingScripts(t *testing.T) {
	home := setTempHome(t)
	cfg := Config{UKARDir: t.TempDir()} // no scripts/hooks in the package
	r := &fakeRunner{available: map[string]bool{"node": true}}

	detail, err := RegisterClaudeHooks(cfg, r)
	if err != nil {
		t.Fatalf("RegisterClaudeHooks: %v", err)
	}
	if !strings.Contains(detail, "pulados") && !strings.Contains(detail, "nenhum hook") {
		t.Fatalf("esperava skip explícito, veio: %s", detail)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("settings.json não escrito: %v", err)
	}
	if strings.Contains(string(raw), "pretooluse-file-read-rag-hint") {
		t.Fatalf("hook dangling registrado apesar do arquivo ausente: %s", raw)
	}
}

func TestRegisterClaudeHooksRegistersExistingScripts(t *testing.T) {
	home := setTempHome(t)
	pkg := t.TempDir()
	hooksDir := filepath.Join(pkg, "scripts", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"pretooluse-file-read-rag-hint.js", "rag-sync.js"} {
		if err := os.WriteFile(filepath.Join(hooksDir, f), []byte("// hook"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{UKARDir: pkg}
	r := &fakeRunner{available: map[string]bool{"node": true}}

	if _, err := RegisterClaudeHooks(cfg, r); err != nil {
		t.Fatalf("RegisterClaudeHooks: %v", err)
	}

	if issues := checkClaudeRefs(); len(issues) > 0 {
		t.Fatalf("referências quebradas após registro: %v", issues)
	}
	raw, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if !strings.Contains(string(raw), "rag-sync.js") {
		t.Fatalf("hook não registrado: %s", raw)
	}
}

func TestRegisterClaudeHooksReplacesStaleUKAREntries(t *testing.T) {
	home := setTempHome(t)
	settingsDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(settingsDir, 0755); err != nil {
		t.Fatal(err)
	}
	stale := `{"hooks":{"PostToolUse":[{"_ukar":true,"matcher":"Bash","hooks":[{"type":"command","command":"node /old/gone.js"}]},{"matcher":"Bash","hooks":[{"type":"command","command":"echo user-hook"}]}]}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(stale), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{UKARDir: t.TempDir()}
	r := &fakeRunner{available: map[string]bool{"node": true}}

	if _, err := RegisterClaudeHooks(cfg, r); err != nil {
		t.Fatalf("RegisterClaudeHooks: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(settingsDir, "settings.json"))
	if strings.Contains(string(raw), "/old/gone.js") {
		t.Fatalf("entrada _ukar stale não removida: %s", raw)
	}
	if !strings.Contains(string(raw), "user-hook") {
		t.Fatalf("hook do usuário foi removido indevidamente: %s", raw)
	}
}

func TestRegisterStatuslineSkippedWhenScriptMissing(t *testing.T) {
	setTempHome(t)
	cfg := Config{UKARDir: t.TempDir()}
	r := &fakeRunner{available: map[string]bool{"bash": true, "jq": true}}

	detail, err := RegisterStatusline(cfg, r)
	if err != nil {
		t.Fatalf("RegisterStatusline deve pular, não falhar: %v", err)
	}
	if !strings.Contains(detail, "pulado") {
		t.Fatalf("esperava skip, veio: %s", detail)
	}
}

func TestCheckClaudeRefsDetectsDanglingRefs(t *testing.T) {
	home := setTempHome(t)
	settingsDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(settingsDir, 0755); err != nil {
		t.Fatal(err)
	}
	// The exact v0.4.0 failure mode: registered hook whose file never shipped.
	bad := `{"hooks":{"PreToolUse":[{"_ukar":true,"matcher":"x","hooks":[{"type":"command","command":"node /nowhere/hook.js"}]}]},"statusLine":{"_ukar":true,"type":"command","command":"bash /nowhere/statusline.sh"}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(bad), 0644); err != nil {
		t.Fatal(err)
	}

	issues := checkClaudeRefs()
	if len(issues) != 2 {
		t.Fatalf("esperava 2 referências quebradas, veio %d: %v", len(issues), issues)
	}
}

func TestBuildPlanPreselectsOnlyMissingNonOptional(t *testing.T) {
	// A usable ukar database means: login works and `ukar-migrate status` reports a current, clean schema.
	r := &fakeRunner{available: map[string]bool{"psql": true, "node": true}, runOut: "version=148 dirty=false latest=148 known=true"}
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}

	plan := BuildPlan(cfg, r)
	byKey := map[DepKey]Dependency{}
	for _, d := range plan {
		byKey[d.Key] = d
	}

	if !byKey[DepPostgres].Installed || byKey[DepPostgres].Selected {
		t.Fatalf("postgres presente deveria vir instalado e não selecionado: %+v", byKey[DepPostgres])
	}
	if byKey[DepOllama].Installed || !byKey[DepOllama].Selected {
		t.Fatalf("ollama ausente deveria vir pré-selecionado: %+v", byKey[DepOllama])
	}
	if byKey[DepTLCRS].Selected {
		t.Fatalf("%s é opcional e não deve vir pré-selecionado", DepTLCRS)
	}
	// DepService (background auto-start) is deliberately NOT optional
	// (CD-INSTALLER-AUTOSTART-SERVICE-DEFAULT) — it must pre-select like any
	// other missing dependency, or ukar-core never ends up running on its own.
	if !byKey[DepService].Selected {
		t.Fatalf("%s está ausente e deveria vir pré-selecionado por padrão", DepService)
	}
	// The full plan covers runtime dependencies and NEVER installs AI coding harnesses.
	for _, required := range []DepKey{DepGit, DepNode, DepPostgres, DepOllama, DepModels} {
		if _, ok := byKey[required]; !ok {
			t.Fatalf("plano não cobre dependência %s", required)
		}
	}
	for _, d := range plan {
		low := strings.ToLower(d.Name)
		if d.Key == "claude-cli" || d.Key == "opencode-cli" || strings.Contains(low, "claude") || strings.Contains(low, "opencode") {
			t.Fatalf("BuildPlan must never install AI coding harness %q (%s)", d.Name, d.Key)
		}
	}
	if byKey[DepGit].Selected != true {
		t.Fatalf("git ausente deveria vir pré-selecionado")
	}
}

func TestSetupEnvWritesVarsUkarCoreReads(t *testing.T) {
	home := setTempHome(t)
	cfg := Config{UKARDir: "/opt/ukar", WorkspaceID: "ws1"}

	if err := SetupEnv(cfg); err != nil {
		t.Fatalf("SetupEnv: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".ukar", "env"))
	if err != nil {
		t.Fatalf("~/.ukar/env não escrito: %v", err)
	}
	content := string(raw)
	// ukar-core reads OLLAMA_URL / FILE_BASE_PATH / UKAR_PG_DSN — the old names
	// (UKAR_OLLAMA_URL / UKAR_BASE_PATH) were dead config.
	for _, want := range []string{"OLLAMA_URL=", "FILE_BASE_PATH=", "UKAR_PG_DSN=", "OLLAMA_REASONING_MODEL=gpt-oss:20b"} {
		if !strings.Contains(content, want) {
			t.Fatalf("env file sem %s:\n%s", want, content)
		}
	}
	// CD-WORKSPACE-GLOBAL-PIN: no workspace pin, even with cfg.WorkspaceID set.
	for _, dead := range []string{"UKAR_OLLAMA_URL", "UKAR_BASE_PATH", "UKAR_WORKSPACE_ID"} {
		if strings.Contains(content, dead) {
			t.Fatalf("env file com var morta %s:\n%s", dead, content)
		}

	}
}

func TestFilterByCLITarget(t *testing.T) {
	r := &fakeRunner{available: map[string]bool{}}
	plan := BuildPlan(Config{UKARDir: t.TempDir()}, r)

	has := func(deps []Dependency, key DepKey) bool {
		for _, d := range deps {
			if d.Key == key {
				return true
			}
		}
		return false
	}

	for _, target := range []string{"claude", "both", "all"} {
		filtered := FilterByCLITarget(append([]Dependency(nil), plan...), target)
		if has(filtered, "claude-cli") || has(filtered, "opencode-cli") {
			t.Fatalf("target %s: must never include harness CLI installs", target)
		}
		if DetectOS() != OSWindows && !has(filtered, DepJq) {
			t.Fatalf("target %s: expected jq (Claude statusline)", target)
		}
	}

	for _, target := range []string{"opencode", "cursor"} {
		filtered := FilterByCLITarget(append([]Dependency(nil), plan...), target)
		if has(filtered, "claude-cli") || has(filtered, "opencode-cli") {
			t.Fatalf("target %s: must never include harness CLI installs", target)
		}
		if has(filtered, DepJq) {
			t.Fatalf("target %s: jq (Claude statusline) should be removed", target)
		}
	}

	// Empty target defaults to claude (flag default).
	if !TargetIncludesClaude("") || TargetIncludesOpencode("") {
		t.Fatalf("target vazio deve equivaler a claude")
	}
}
