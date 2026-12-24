package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	infraextplugin "github.com/samuraisatoshi/ukar/internal/infra/extplugin"
)

const pluginRegistryRelPath = "config/external-plugins.yaml"

type pluginSyncAction struct {
	Key     string         `json:"key"`
	Tool    string         `json:"tool"`
	Payload map[string]any `json:"payload"`
}

type pluginSyncCounts struct {
	Rejections int `json:"rejections"`
	Spends     int `json:"spends"`
	Promotions int `json:"promotions"`
}

type pluginSyncSummary struct {
	Plugin    string             `json:"plugin"`
	Workspace string             `json:"workspace,omitempty"`
	DryRun    bool               `json:"dry_run"`
	Repo      string             `json:"repo"`
	Campaigns []string           `json:"campaigns"`
	Synced    pluginSyncCounts   `json:"synced"`
	Skipped   pluginSyncCounts   `json:"skipped"`
	Planned   []pluginSyncAction `json:"planned,omitempty"`
	Errors    []string           `json:"errors,omitempty"`
}

type pluginSyncState struct {
	Entries map[string][]string `json:"entries"` // "<workspace>:<plugin>" -> sorted keys
}

func cmdPlugin(args []string) int {
	if len(args) == 0 {
		pluginUsage()
		return 2
	}
	ctx := context.Background()
	regPath := flagStrOpt(args, "--registry", pluginRegistryRelPath)
	descs, err := infraextplugin.LoadDescriptors(regPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	runner := infraextplugin.NewExecRunner(exec.LookPath)

	switch args[0] {
	case "list":
		printJSON(map[string]any{"plugins": descs})
		return 0
	case "status":
		name := flagStrOpt(args[1:], "--plugin", "")
		if name != "" {
			desc, ok := findDescriptor(descs, name)
			if !ok {
				fmt.Fprintf(os.Stderr, "unknown plugin %q in %s\n", name, regPath)
				return 2
			}
			st := runner.ProbeStatus(ctx, desc)
			printJSON(st)
			if st.State != "installed" {
				return 1
			}
			return 0
		}
		out := make(map[string]extplugin.PluginStatus, len(descs))
		for _, d := range descs {
			out[d.Name] = runner.ProbeStatus(ctx, d)
		}
		printJSON(map[string]any{"plugins": out})
		return 0
	case "doctor":
		name := flagStrOpt(args[1:], "--plugin", "")
		if name == "" {
			fmt.Fprintln(os.Stderr, "usage: ukar-cli plugin doctor --plugin <name> [--repo <path>]")
			return 2
		}
		desc, ok := findDescriptor(descs, name)
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown plugin %q in %s\n", name, regPath)
			return 2
		}
		repo := flagStrOpt(args[1:], "--repo", "")
		bin, err := runner.Locate(ctx, desc)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		report, err := runner.Doctor(ctx, bin.Path, repo)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		printJSON(report)
		if !report.OK {
			return 1
		}
		return 0
	case "sync":
		return runPluginSync(ctx, runner, descs, regPath, args[1:])
	case "-h", "--help", "help":
		pluginUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown plugin subcommand: %s\n", args[0])
		pluginUsage()
		return 2
	}
}

func pluginUsage() {
	fmt.Print(`ukar-cli plugin — Generic external plugin contract bridge

Usage:
  ukar-cli plugin list [--registry <path>]
  ukar-cli plugin status [--plugin <name>] [--registry <path>]
  ukar-cli plugin doctor --plugin <name> [--repo <path>] [--registry <path>]
  ukar-cli plugin sync --plugin <name> --workspace <id> [--repo <path>] [--campaign <slug>] [--since <ms|ISO-8601>] [--ref k=v] [--dry-run] [--registry <path>]
`)
}

func findDescriptor(descs []extplugin.PluginDescriptor, name string) (extplugin.PluginDescriptor, bool) {
	for _, d := range descs {
		if strings.EqualFold(d.Name, name) {
			return d, true
		}
	}
	return extplugin.PluginDescriptor{}, false
}

func canonicalAbsPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		raw = wd
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func verifyRepoMatchesWorkspace(ctx context.Context, cli *client, workspaceID, repoPath string) error {
	if strings.TrimSpace(workspaceID) == "" {
		return fmt.Errorf("--workspace is required for plugin sync (never inferred implicitly)")
	}
	var resp struct {
		DisambiguationRequired bool `json:"disambiguation_required"`
		Workspace              *struct {
			ID string `json:"ID"`
		} `json:"workspace"`
	}
	if err := cli.call(ctx, "workspace.resolve-path", map[string]any{"path": repoPath}, &resp); err != nil {
		return fmt.Errorf("resolve repo path %q in ukar-core: %w", repoPath, err)
	}
	if resp.DisambiguationRequired || resp.Workspace == nil || resp.Workspace.ID == "" {
		return fmt.Errorf("cross-workspace isolation: repo %q does not match any registered workspace", repoPath)
	}
	if !strings.EqualFold(resp.Workspace.ID, workspaceID) {
		return fmt.Errorf("cross-workspace isolation: repo %q belongs to workspace %q, not %q", repoPath, resp.Workspace.ID, workspaceID)
	}
	return nil
}

func runPluginSync(ctx context.Context, runner extplugin.RunnerPort, descs []extplugin.PluginDescriptor, regPath string, args []string) int {
	name := flagStrOpt(args, "--plugin", "")
	if name == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli plugin sync --plugin <name> --workspace <id> [--repo <path>] [--dry-run]")
		return 2
	}
	desc, ok := findDescriptor(descs, name)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown plugin %q in %s\n", name, regPath)
		return 2
	}
	explicitWS := strings.TrimSpace(flagStrOpt(args, "--workspace", ""))
	dryRun := hasFlag(args, "--dry-run")
	if !dryRun && explicitWS == "" {
		fmt.Fprintln(os.Stderr, "--workspace is required for plugin sync (never inferred from UKAR_WORKSPACE_ID)")
		return 2
	}

	repoAbs, err := canonicalAbsPath(flagStrOpt(args, "--repo", ""))
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve --repo path: %v\n", err)
		return 2
	}

	cli := newClient()
	cli.workspace = explicitWS
	if !dryRun {
		if err := verifyRepoMatchesWorkspace(ctx, cli, explicitWS, repoAbs); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}

	bin, err := runner.Locate(ctx, desc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exported, err := runner.Export(ctx, bin.Path, repoAbs, extplugin.ExportOptions{
		Campaign: flagStrOpt(args, "--campaign", ""),
		Include:  "all",
		Since:    flagStrOpt(args, "--since", ""),
		Refs:     flagMulti(args, "--ref"),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	statePath := filepath.Join(repoAbs, ".ukar", "plugin-sync-state.json")
	summary, err := executePluginSync(ctx, desc.Name, cli, exported, statePath, dryRun)
	printJSON(summary)
	if err != nil || len(summary.Errors) > 0 {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	return 0
}

func planPluginSync(workspaceID, pluginName string, exported extplugin.ExportPayload) []pluginSyncAction {
	actions := make([]pluginSyncAction, 0, len(exported.Rejections)+len(exported.Spends)+len(exported.Promotions))
	for _, rej := range exported.Rejections {
		key := fmt.Sprintf("extplugin:%s:rejection:%s:%s", pluginName, rej.Campaign, rej.Variant)
		payload := map[string]any{
			"workspace_id":  workspaceID,
			"approach":      fmt.Sprintf("%s:%s:%s (%s)", pluginName, rej.Campaign, shortID(rej.Variant), rej.Claim),
			"error_summary": rej.Reason,
		}
		if card := findRef(rej.Refs, "card"); card != "" {
			payload["card_id"] = card
		}
		actions = append(actions, pluginSyncAction{Key: key, Tool: "context.failed-attempt-record", Payload: payload})
	}
	for _, sp := range exported.Spends {
		key := fmt.Sprintf("extplugin:%s:spend:%s:%d", pluginName, sp.Campaign, sp.ID)
		payload := map[string]any{
			"requestId":    key,
			"agentId":      sp.Agent,
			"model":        "external-plugin:" + pluginName,
			"inputTokens":  sp.Tokens,
			"outputTokens": 0,
			"operation":    fmt.Sprintf("%s:%s:%d %s", pluginName, sp.Campaign, sp.ID, strings.TrimSpace(sp.Note)),
		}
		if card := findRef(sp.Refs, "card"); card != "" {
			payload["cardId"] = card
		}
		if sprint := findRef(sp.Refs, "sprint"); sprint != "" {
			payload["sprintId"] = sprint
		}
		actions = append(actions, pluginSyncAction{Key: key, Tool: "token.record", Payload: payload})
	}
	for _, prom := range exported.Promotions {
		if prom.Phase != "done" {
			continue
		}
		commit := ""
		if prom.Commit != nil && *prom.Commit != "" {
			commit = " commit=" + *prom.Commit
		}
		note := fmt.Sprintf(
			"External plugin %s promoted %s (campaign=%s kind=%s dest=%s%s%s)",
			pluginName,
			shortID(prom.Variant),
			prom.Campaign,
			prom.Kind,
			prom.Dest,
			commit,
			formatRefs(prom.Refs),
		)
		tags := []string{"external-plugin", pluginName, pluginName + "_promotion"}
		if card := findRef(prom.Refs, "card"); card != "" {
			tags = append(tags, "card:"+card)
		}
		payload := map[string]any{
			"workspaceId": workspaceID,
			"content":     note,
			"type":        "decision",
			"tags":        tags,
		}
		key := fmt.Sprintf("extplugin:%s:promotion:%s:%s:%s", pluginName, prom.Campaign, prom.Variant, prom.Dest)
		actions = append(actions, pluginSyncAction{Key: key, Tool: "context.note-add", Payload: payload})
	}
	return actions
}

func executePluginSync(ctx context.Context, pluginName string, cli *client, exported extplugin.ExportPayload, statePath string, dryRun bool) (pluginSyncSummary, error) {
	state, err := loadSyncState(statePath)
	if err != nil {
		return pluginSyncSummary{}, err
	}
	bucket := strings.ToLower(cli.workspace) + ":" + strings.ToLower(pluginName)
	seen := make(map[string]struct{}, len(state.Entries[bucket]))
	for _, k := range state.Entries[bucket] {
		seen[k] = struct{}{}
	}

	actions := planPluginSync(cli.workspace, pluginName, exported)
	summary := pluginSyncSummary{
		Plugin:    pluginName,
		Workspace: cli.workspace,
		DryRun:    dryRun,
		Repo:      exported.Repo,
		Campaigns: exported.Campaigns,
	}

	var pending []pluginSyncAction
	for _, a := range actions {
		if _, dup := seen[a.Key]; dup {
			bumpCount(&summary.Skipped, a.Tool)
			continue
		}
		pending = append(pending, a)
	}

	if dryRun {
		summary.Planned = pending
		for _, a := range pending {
			bumpCount(&summary.Synced, a.Tool)
		}
		return summary, nil
	}

	changed := false
	for _, a := range pending {
		if err := cli.call(ctx, a.Tool, a.Payload, nil); err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", a.Tool, err))
			continue
		}
		seen[a.Key] = struct{}{}
		bumpCount(&summary.Synced, a.Tool)
		changed = true
	}

	if changed {
		keys := make([]string, 0, len(seen))
		for k := range seen {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		state.Entries[bucket] = keys
		if err := saveSyncState(statePath, state); err != nil {
			return summary, err
		}
	}
	return summary, nil
}

func loadSyncState(path string) (pluginSyncState, error) {
	out := pluginSyncState{Entries: make(map[string][]string)}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, fmt.Errorf("read sync state %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("parse sync state %s: %w", path, err)
	}
	if out.Entries == nil {
		out.Entries = make(map[string][]string)
	}
	return out, nil
}

func saveSyncState(path string, st pluginSyncState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create sync state dir: %w", err)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write temp sync state %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename sync state %s: %w", path, err)
	}
	return nil
}

func bumpCount(c *pluginSyncCounts, tool string) {
	switch tool {
	case "context.failed-attempt-record":
		c.Rejections++
	case "token.record":
		c.Spends++
	case "context.note-add":
		c.Promotions++
	}
}

func findRef(refs []extplugin.RefTag, key string) string {
	for _, r := range refs {
		if r.Key == key {
			return r.Value
		}
	}
	return ""
}

func formatRefs(refs []extplugin.RefTag) string {
	if len(refs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(refs))
	for _, r := range refs {
		parts = append(parts, r.Key+"="+r.Value)
	}
	return " refs=" + strings.Join(parts, ",")
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// flagStrOpt supports both `--flag value` and `--flag=value`.
func flagStrOpt(args []string, name, def string) string {
	prefix := name + "="
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(args[i], prefix) {
			return strings.TrimPrefix(args[i], prefix)
		}
	}
	return def
}

func flagMulti(args []string, name string) []string {
	var out []string
	prefix := name + "="
	for i := 0; i < len(args); i++ {
		if args[i] == name && i+1 < len(args) {
			out = append(out, args[i+1])
			i++
		} else if strings.HasPrefix(args[i], prefix) {
			out = append(out, strings.TrimPrefix(args[i], prefix))
		}
	}
	return out
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
