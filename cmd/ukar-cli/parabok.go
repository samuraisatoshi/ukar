package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/parabok"
)

type syncAction struct {
	Tool    string         `json:"tool"`
	Payload map[string]any `json:"payload"`
}

type syncSummary struct {
	Workspace string       `json:"workspace,omitempty"`
	DryRun    bool         `json:"dry_run"`
	Repo      string       `json:"repo"`
	Campaigns []string     `json:"campaigns"`
	Synced    syncCounts   `json:"synced"`
	Planned   []syncAction `json:"planned,omitempty"`
	Errors    []string     `json:"errors,omitempty"`
}

type syncCounts struct {
	Rejections int `json:"rejections"`
	Spends     int `json:"spends"`
	Promotions int `json:"promotions"`
}

func cmdParabok(args []string) int {
	if len(args) == 0 {
		parabokUsage()
		return 2
	}
	ctx := context.Background()
	switch args[0] {
	case "status":
		status := parabok.ProbeStatus(ctx, os.Getenv(parabok.EnvBin), exec.LookPath)
		printJSON(status)
		if status.State != "installed" {
			return 1
		}
		return 0
	case "doctor":
		repo := flagStr(args[1:], "--repo", "")
		bin, err := parabok.Locate(ctx, os.Getenv(parabok.EnvBin), exec.LookPath, parabok.MinVersion)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		report, err := parabok.Doctor(ctx, bin.Path, repo)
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
		return runParabokSync(ctx, args[1:])
	case "-h", "--help", "help":
		parabokUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown parabok subcommand: %s\n", args[0])
		parabokUsage()
		return 2
	}
}

func parabokUsage() {
	fmt.Print(`ukar-cli parabok — Official external Parabok plugin bridge

Usage:
  ukar-cli parabok status
  ukar-cli parabok doctor [--repo <path>]
  ukar-cli parabok sync [--repo <path>] [--workspace <id>] [--campaign <slug>] [--since <ms|ISO-8601>] [--ref k=v] [--dry-run]
`)
}

func runParabokSync(ctx context.Context, args []string) int {
	repo := flagStr(args, "--repo", "")
	campaign := flagStr(args, "--campaign", "")
	since := flagStr(args, "--since", "")
	refs := flagMulti(args, "--ref")
	dryRun := hasFlag(args, "--dry-run")

	bin, err := parabok.Locate(ctx, os.Getenv(parabok.EnvBin), exec.LookPath, parabok.MinVersion)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exported, err := parabok.Export(ctx, bin.Path, repo, parabok.ExportOptions{
		Campaign: campaign,
		Include:  "all",
		Since:    since,
		Refs:     refs,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	cli := newClient()
	if ws := flagStr(args, "--workspace", ""); ws != "" {
		cli.workspace = ws
	}
	if !dryRun {
		if err := cli.ensureWorkspace(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}

	summary := executeParabokSync(ctx, cli, exported, dryRun)
	printJSON(summary)
	if len(summary.Errors) > 0 {
		return 1
	}
	return 0
}

func planParabokSync(exported parabok.ExportPayload) []syncAction {
	actions := make([]syncAction, 0, len(exported.Rejections)+len(exported.Spends)+len(exported.Promotions))
	for _, rej := range exported.Rejections {
		payload := map[string]any{
			"approach":   fmt.Sprintf("parabok:%s:%s (%s)", rej.Campaign, shortID(rej.Variant), rej.Claim),
			"error":      rej.Reason,
			"root_cause": fmt.Sprintf("rejected in parabok campaign %s (variant %s)", rej.Campaign, rej.Variant),
		}
		if card := findRef(rej.Refs, "card"); card != "" {
			payload["card_id"] = card
		}
		actions = append(actions, syncAction{Tool: "context.failed-attempt-record", Payload: payload})
	}
	for _, sp := range exported.Spends {
		payload := map[string]any{
			"agent_id":     sp.Agent,
			"total_tokens": sp.Tokens,
			"operation":    fmt.Sprintf("parabok:%s:%d %s", sp.Campaign, sp.ID, strings.TrimSpace(sp.Note)),
		}
		if card := findRef(sp.Refs, "card"); card != "" {
			payload["card_id"] = card
		}
		if epic := findRef(sp.Refs, "epic"); epic != "" {
			payload["epic_id"] = epic
		}
		actions = append(actions, syncAction{Tool: "token.record", Payload: payload})
	}
	for _, prom := range exported.Promotions {
		if prom.Phase != "done" {
			continue
		}
		commit := ""
		if prom.Commit != nil && *prom.Commit != "" {
			commit = " commit=" + *prom.Commit
		}
		refList := formatRefs(prom.Refs)
		note := fmt.Sprintf(
			"Parabok promoted %s (campaign=%s kind=%s dest=%s%s%s)",
			shortID(prom.Variant),
			prom.Campaign,
			prom.Kind,
			prom.Dest,
			commit,
			refList,
		)
		payload := map[string]any{"note": note, "category": "parabok_promotion"}
		if card := findRef(prom.Refs, "card"); card != "" {
			payload["card_id"] = card
		}
		actions = append(actions, syncAction{Tool: "context.note-add", Payload: payload})
	}
	return actions
}

func executeParabokSync(ctx context.Context, cli *client, exported parabok.ExportPayload, dryRun bool) syncSummary {
	actions := planParabokSync(exported)
	summary := syncSummary{
		Workspace: cli.workspace,
		DryRun:    dryRun,
		Repo:      exported.Repo,
		Campaigns: exported.Campaigns,
	}
	if dryRun {
		summary.Planned = actions
		for _, a := range actions {
			bumpCount(&summary.Synced, a.Tool)
		}
		return summary
	}
	for _, a := range actions {
		if err := cli.call(ctx, a.Tool, a.Payload, nil); err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", a.Tool, err))
			continue
		}
		bumpCount(&summary.Synced, a.Tool)
	}
	return summary
}

func bumpCount(c *syncCounts, tool string) {
	switch tool {
	case "context.failed-attempt-record":
		c.Rejections++
	case "token.record":
		c.Spends++
	case "context.note-add":
		c.Promotions++
	}
}

func findRef(refs []parabok.RefTag, key string) string {
	for _, r := range refs {
		if r.Key == key {
			return r.Value
		}
	}
	return ""
}

func formatRefs(refs []parabok.RefTag) string {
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
