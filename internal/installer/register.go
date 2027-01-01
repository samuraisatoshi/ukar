package installer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code file layout (same on macOS/Linux/Windows, under the user home):
//   ~/.claude.json           — global config, top-level "mcpServers"
//   ~/.claude/settings.json  — settings: "hooks", "statusLine"
// v0.4.0 installers wrote mcpServers into settings.json (ignored by Claude
// Code) and on Windows into %APPDATA%\Claude (Claude Desktop) — both wrong.
//
// Cursor IDE file layout (CD-INSTALLER-CURSOR-GOVERNANCE-PARITY), same path
// shape on every OS:
//   ~/.cursor/mcp.json       — global config, top-level "mcpServers"
// Same {command,args,env} stdio shape as Claude Code's ~/.claude.json — no
// governance hook equivalent registered yet, see RegisterCursorMCP's doc
// comment for why.

func claudeGlobalConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".claude.json"), nil
}

func claudeSettingsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

func opencodeConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "opencode", "opencode.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".config", "opencode", "opencode.json"), nil
}

// cursorConfigPath is Cursor's GLOBAL mcp.json (applies to every project the
// user opens), same path shape on every OS (~/.cursor/mcp.json —
// %USERPROFILE%\.cursor\mcp.json on Windows via os.UserHomeDir()). Cursor
// also honors a project-level <repo>/.cursor/mcp.json that overrides the
// global one by server name — this installer only ever writes the global
// file, same scope as RegisterClaudeMCP writing ~/.claude.json.
func cursorConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".cursor", "mcp.json"), nil
}

// RenderMCPServers loads config/mcp.json.template and substitutes {{UKAR_DIR}}.
// Paths use forward slashes on every OS — node accepts them on Windows and
// JSON stays escape-free.
//
// Deliberately does NOT bake a workspace id into the rendered servers'
// env (CD-MCP-HARDCODED-WORKSPACE-ENV): a fixed UKAR_WORKSPACE_ID here would
// permanently override the per-session, cwd-based resolution the MCP client
// already does (coreClient.ts's workspace.resolve-path fallback) for every
// future Claude Code session — defeating multi-workspace use on the same
// install and any later `export UKAR_WORKSPACE_ID=...` shell override.
func RenderMCPServers(cfg Config) (map[string]json.RawMessage, error) {
	tpl := filepath.Join(cfg.UKARDir, "config", "mcp.json.template")
	raw, err := os.ReadFile(tpl)
	if err != nil {
		return nil, fmt.Errorf("MCP template not found (%s): %w", tpl, err)
	}
	rendered := strings.ReplaceAll(string(raw), "{{UKAR_DIR}}", filepath.ToSlash(cfg.UKARDir))

	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(rendered), &doc); err != nil {
		return nil, fmt.Errorf("invalid MCP template: %w", err)
	}
	if len(doc.MCPServers) == 0 {
		return nil, fmt.Errorf("template MCP sem mcpServers")
	}
	return doc.MCPServers, nil
}

// readJSONFile loads dest into a generic map ({} when absent or corrupt-empty).
func readJSONFile(path string) (map[string]any, error) {
	doc := map[string]any{}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return doc, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return doc, nil
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s holds invalid JSON. Fix or remove the file: %w", path, err)
	}
	return doc, nil
}

func writeJSONFile(path string, doc map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

// RegisterClaudeMCP merges the rendered mcpServers into ~/.claude.json.
func RegisterClaudeMCP(cfg Config) (string, error) {
	servers, err := RenderMCPServers(cfg)
	if err != nil {
		return "", err
	}
	path, err := claudeGlobalConfigPath()
	if err != nil {
		return "", err
	}
	doc, err := readJSONFile(path)
	if err != nil {
		return "", err
	}
	existing, _ := doc["mcpServers"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	for name, raw := range servers {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return "", fmt.Errorf("server %s: %w", name, err)
		}
		existing[name] = v
	}
	doc["mcpServers"] = existing
	if err := writeJSONFile(path, doc); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d servers MCP registrados em %s", len(servers), path), nil
}

// RegisterCursorMCP merges the rendered mcpServers into ~/.cursor/mcp.json.
// Cursor's stdio server shape ({command,args,env}) is identical to Claude
// Code's — no translation needed, unlike RegisterOpencode.
//
// Known gaps, deliberately NOT addressed by this function (CD-INSTALLER-
// CURSOR-GOVERNANCE-PARITY, see card report for the full context):
//   - No governance hook adapter ships for Cursor yet — only MCP visibility.
//     Cursor's own hooks mechanism (beforeShellExecution/beforeMCPExecution)
//     has community-reported fail-open bugs (malformed-JSON response silently
//     allows instead of blocking; only the first hook in a trigger array
//     runs) that make it unsafe to treat as a Claude-Code-hook-equivalent
//     security boundary without first testing those failure modes for real.
//   - Workspace resolution (ukar-mcp's CoreClient#workspace(), cwd-at-spawn,
//     cached for the process lifetime) assumes one MCP server process per
//     project — true for Claude Code CLI/opencode CLI (spawned per terminal
//     session). Whether Cursor spawns one process per open window/folder, or
//     reuses a single process across every window for a GLOBAL mcp.json
//     entry, is unconfirmed; the latter would make every Cursor window
//     resolve to whichever workspace the first-spawned process saw. Verify
//     in a real multi-window Cursor session before relying on multi-workspace
//     use through this registration.
func RegisterCursorMCP(cfg Config) (string, error) {
	servers, err := RenderMCPServers(cfg)
	if err != nil {
		return "", err
	}
	path, err := cursorConfigPath()
	if err != nil {
		return "", err
	}
	doc, err := readJSONFile(path)
	if err != nil {
		return "", err
	}
	existing, _ := doc["mcpServers"].(map[string]any)
	if existing == nil {
		existing = map[string]any{}
	}
	for name, raw := range servers {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return "", fmt.Errorf("server %s: %w", name, err)
		}
		existing[name] = v
	}
	doc["mcpServers"] = existing
	if err := writeJSONFile(path, doc); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d servers MCP registrados em %s", len(servers), path), nil
}

func hookEntry(matcher, command string, async bool) map[string]any {
	inner := map[string]any{"type": "command", "command": command}
	if async {
		inner["async"] = true
	}
	return map[string]any{
		"_ukar":    true,
		"matcher": matcher,
		"hooks":   []any{inner},
	}
}

// filterUKAREntries drops previously registered UKAR-managed entries (_ukar).
func filterUKAREntries(list any) []any {
	items, _ := list.([]any)
	var kept []any
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if flag, ok := m["_ukar"].(bool); ok && flag {
				continue
			}
		}
		kept = append(kept, it)
	}
	return kept
}

// RegisterClaudeHooks registers UKAR hooks in ~/.claude/settings.json —
// defensively: a hook is only registered when its script file exists in the
// package AND node is available; nothing is ever registered dangling.
func RegisterClaudeHooks(cfg Config, r Runner) (string, error) {
	path, err := claudeSettingsPath()
	if err != nil {
		return "", err
	}
	if !r.LookPath("node") {
		return "node ausente — hooks não registrados (rode de novo após instalar Node.js)", nil
	}

	type hookSpec struct {
		event   string
		matcher string
		script  string
		async   bool
	}
	hooksDir := filepath.Join(cfg.UKARDir, "scripts", "hooks")
	specs := []hookSpec{
		// Governance (CD-GUARDRAIL-BASH-FILE-MUTATION-GAP / CD-INSTALLER-TUI-GOVERNANCE-PARITY):
		// matcher blanket porque cada policy de ukar-policy.js já filtra por toolName internamente.
		{"PreToolUse", "*", filepath.Join(hooksDir, "guardrails.js"), false},
		{"PreToolUse", "mcp__ukar-code__file_read", filepath.Join(hooksDir, "pretooluse-file-read-rag-hint.js"), false},
		{"PostToolUse", "Bash", filepath.Join(hooksDir, "rag-sync.js"), true},
		// A2A (EP-123): announce/receive/deregister. a2a-stop MUST be on SessionEnd,
		// never Stop (Stop fires every turn-end → idle agents flap offline;
		// CD-A2A-STOP-SESSIONEND). a2a-session spawns the a2a-subscribe daemon and
		// requires a2a-client/envelope/guard.js (shipped alongside).
		{"SessionStart", "", filepath.Join(hooksDir, "a2a-session.js"), true},
		{"PreCompact", "", filepath.Join(hooksDir, "ukar-precompact.js"), false},
		{"PreToolUse", "*", filepath.Join(hooksDir, "a2a-receive.js"), false},
		{"SessionEnd", "", filepath.Join(hooksDir, "a2a-stop.js"), false},
	}

	doc, err := readJSONFile(path)
	if err != nil {
		return "", err
	}
	hooks, _ := doc["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	// Always clear stale UKAR entries so an upgrade never leaves dangling refs.
	hooks["PreToolUse"] = filterUKAREntries(hooks["PreToolUse"])
	hooks["PostToolUse"] = filterUKAREntries(hooks["PostToolUse"])
	hooks["SessionStart"] = filterUKAREntries(hooks["SessionStart"])
	hooks["PreCompact"] = filterUKAREntries(hooks["PreCompact"])
	hooks["SessionEnd"] = filterUKAREntries(hooks["SessionEnd"])

	var registered, missing []string
	for _, s := range specs {
		if _, err := os.Stat(s.script); err != nil {
			missing = append(missing, filepath.Base(s.script))
			continue
		}
		list, _ := hooks[s.event].([]any)
		hooks[s.event] = append(list, hookEntry(s.matcher, "node "+filepath.ToSlash(s.script), s.async))
		registered = append(registered, filepath.Base(s.script))
	}
	doc["hooks"] = hooks
	if err := writeJSONFile(path, doc); err != nil {
		return "", err
	}

	detail := fmt.Sprintf("hooks registrados: %s", strings.Join(registered, ", "))
	if len(registered) == 0 {
		detail = "nenhum hook registrado"
	}
	if len(missing) > 0 {
		detail += fmt.Sprintf(" (ausentes no pacote, pulados: %s)", strings.Join(missing, ", "))
	}
	return detail, nil
}

// RegisterStatusline installs the Powerline statusline (macOS/Linux only —
// it is a bash+jq script). Skipped, never failed, when prerequisites are
// missing; on Windows it is always skipped.
func RegisterStatusline(cfg Config, r Runner) (string, error) {
	if DetectOS() == OSWindows {
		return "statusline pulado no Windows (script bash)", nil
	}
	src := filepath.Join(cfg.UKARDir, "scripts", "statusline-command.sh")
	if _, err := os.Stat(src); err != nil {
		return "statusline-command.sh ausente no pacote — pulado", nil
	}
	if !r.LookPath("bash") || !r.LookPath("jq") {
		return "bash/jq ausentes — statusline pulado (instale jq e rode de novo)", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(home, ".claude", "statusline-command.sh")
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, data, 0755); err != nil {
		return "", err
	}

	path, err := claudeSettingsPath()
	if err != nil {
		return "", err
	}
	doc, err := readJSONFile(path)
	if err != nil {
		return "", err
	}
	doc["statusLine"] = map[string]any{
		"_ukar": true, "type": "command", "command": "bash " + filepath.ToSlash(dst),
	}
	if err := writeJSONFile(path, doc); err != nil {
		return "", err
	}
	return "statusline registrado (" + dst + ")", nil
}

// RegisterOpencode translates mcpServers to opencode's config schema.
func RegisterOpencode(cfg Config) (string, error) {
	servers, err := RenderMCPServers(cfg)
	if err != nil {
		return "", err
	}
	path, err := opencodeConfigPath()
	if err != nil {
		return "", err
	}
	doc, err := readJSONFile(path)
	if err != nil {
		return "", err
	}
	if _, ok := doc["$schema"]; !ok {
		doc["$schema"] = "https://opencode.ai/config.json"
	}
	mcp, _ := doc["mcp"].(map[string]any)
	if mcp == nil {
		mcp = map[string]any{}
	}
	for name, raw := range servers {
		var s struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", fmt.Errorf("server %s: %w", name, err)
		}
		entry := map[string]any{
			"type":    "local",
			"command": append([]string{s.Command}, s.Args...),
			"enabled": true,
		}
		if len(s.Env) > 0 {
			entry["environment"] = s.Env
		}
		mcp[name] = entry
	}
	doc["mcp"] = mcp
	if err := writeJSONFile(path, doc); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d servers MCP registrados em %s", len(servers), path), nil
}

// opencodePluginsDir mirrors opencodeConfigPath's XDG_CONFIG_HOME/~/.config
// resolution, one level down into OpenCode's global plugins directory.
func opencodePluginsDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "opencode", "plugins"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".config", "opencode", "plugins"), nil
}

const (
	ukarCoreRepoBeginMarker = "# UKAR_CORE_REPO managed by UKAR installer begin"
	ukarCoreRepoEndMarker   = "# UKAR_CORE_REPO managed by UKAR installer end"
)

// shellProfilePath picks the profile UKAR_CORE_REPO is persisted into — zsh
// on macOS, bash on Linux — mirroring install-macos.sh/install-linux.sh.
func shellProfilePath(home string, goos OS) string {
	if goos == OSMacOS {
		return filepath.Join(home, ".zshrc")
	}
	return filepath.Join(home, ".bashrc")
}

// persistUKARCoreRepoUnix appends an idempotent, delimited UKAR_CORE_REPO
// export block to the shell profile. A prior block is stripped by its
// markers before re-adding, so re-running the installer never duplicates it.
func persistUKARCoreRepoUnix(cfg Config) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	profile := shellProfilePath(home, DetectOS())
	existing := ""
	if raw, err := os.ReadFile(profile); err == nil {
		existing = string(raw)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if begin := strings.Index(existing, ukarCoreRepoBeginMarker); begin != -1 {
		if end := strings.Index(existing, ukarCoreRepoEndMarker); end != -1 {
			existing = existing[:begin] + existing[end+len(ukarCoreRepoEndMarker):]
		}
	}
	block := fmt.Sprintf("\n%s\nexport UKAR_CORE_REPO=%q\n%s\n", ukarCoreRepoBeginMarker, cfg.UKARDir, ukarCoreRepoEndMarker)
	if err := os.WriteFile(profile, []byte(existing+block), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("UKAR_CORE_REPO persistido em %s (abra um novo shell, ou rode 'source %s', para carregar)", profile, profile), nil
}

// persistUKARCoreRepoWindows sets UKAR_CORE_REPO as a User-scope environment
// variable (registry-backed, survives reboots — unlike a process-only
// $env: assignment). No shell-profile concept applies on Windows, so this
// shells out to PowerShell instead, mirroring install.ps1's
// Register-OpencodePlugin. SetEnvironmentVariable itself is already
// idempotent (last write wins; no duplication risk).
func persistUKARCoreRepoWindows(cfg Config, r Runner) (string, error) {
	cmd := fmt.Sprintf("[System.Environment]::SetEnvironmentVariable('UKAR_CORE_REPO', %q, 'User')", cfg.UKARDir)
	if _, err := r.Run("powershell", "-NoProfile", "-Command", cmd); err != nil {
		return "", fmt.Errorf("persistir UKAR_CORE_REPO: %w", err)
	}
	return "UKAR_CORE_REPO persistido como variável de ambiente de usuário (abra um novo shell para carregar)", nil
}

// RegisterOpencodePlugin copies .opencode/plugins/ukar.ts into OpenCode's
// global plugin directory and persists UKAR_CORE_REPO=cfg.UKARDir, so the
// governance plugin applies to every project opened with OpenCode — not
// just this checkout (CD-INSTALLER-TUI-GOVERNANCE-PARITY; mirrors the shell
// installers' register_opencode_plugin / Register-OpencodePlugin). Skipped,
// never failed, when the plugin source is missing from the package.
func RegisterOpencodePlugin(cfg Config, r Runner) (string, error) {
	src := filepath.Join(cfg.UKARDir, ".opencode", "plugins", "ukar.ts")
	if _, err := os.Stat(src); err != nil {
		return "plugin opencode ausente no pacote — registro de governança pulado", nil
	}
	pluginsDir, err := opencodePluginsDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(pluginsDir, 0755); err != nil {
		return "", err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(pluginsDir, "ukar.ts")
	if err := os.WriteFile(dst, data, 0644); err != nil {
		return "", err
	}

	var envDetail string
	if DetectOS() == OSWindows {
		envDetail, err = persistUKARCoreRepoWindows(cfg, r)
	} else {
		envDetail, err = persistUKARCoreRepoUnix(cfg)
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("plugin opencode registrado (%s); %s", dst, envDetail), nil
}
