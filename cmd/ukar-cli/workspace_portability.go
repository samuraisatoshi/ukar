package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func cmdWorkspace(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli workspace <export|import> [flags]")
		return 2
	}
	ctx := context.Background()
	cli := newClient()
	sty := newStyler(detectTUI())
	switch args[0] {
	case "export":
		return runWorkspaceExport(ctx, cli, sty, args[1:])
	case "import":
		return runWorkspaceImport(ctx, cli, sty, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown workspace subcommand: %s\n", args[0])
		return 2
	}
}

func runWorkspaceExport(ctx context.Context, cli *client, sty *styler, args []string) int {
	wsID := strings.TrimSpace(flagStr(args, "--workspace", cli.workspace))
	outPath := strings.TrimSpace(flagStr(args, "--out", ""))
	if wsID == "" || outPath == "" {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+"--workspace and --out are required")
		return 2
	}
	cli.workspace = wsID
	body := map[string]any{
		"workspace_id": wsID,
		"output_path":  outPath,
	}
	if p := flagStr(args, "--profile", ""); p != "" {
		body["profile"] = p
	}
	if r := flagStr(args, "--recipient", ""); r != "" {
		body["recipient"] = r
	}
	if pf := flagStr(args, "--passphrase-file", ""); pf != "" {
		body["passphrase_file"] = pf
	}
	if hasFlag(args, "--include-secrets") {
		body["include_secrets"] = true
	}
	if hasFlag(args, "--include-embeddings") {
		body["include_embeddings"] = true
	}
	return callAndPrintJSON(ctx, cli, sty, "workspace.export", body)
}

func runWorkspaceImport(ctx context.Context, cli *client, sty *styler, args []string) int {
	archive := strings.TrimSpace(flagStr(args, "--archive", ""))
	targetDir := strings.TrimSpace(flagStr(args, "--target-dir", ""))
	if archive == "" || targetDir == "" {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+"--archive and --target-dir are required")
		return 2
	}
	body := map[string]any{
		"archive_path": archive,
		"target_dir":   targetDir,
	}
	if id := flagStr(args, "--target-workspace-id", ""); id != "" {
		body["target_workspace_id"] = id
	}
	if gr := flagStr(args, "--target-git-root", ""); gr != "" {
		body["target_git_root"] = gr
	}
	if c := flagStr(args, "--conflict", ""); c != "" {
		body["conflict_policy"] = c
	}
	if idf := flagStr(args, "--identity", ""); idf != "" {
		body["identity"] = idf
	}
	if pf := flagStr(args, "--passphrase-file", ""); pf != "" {
		body["passphrase_file"] = pf
	}
	if bs := flagStr(args, "--buffer-size", ""); bs != "" {
		body["buffer_size"] = bs
	}
	if hasFlag(args, "--overwrite-vault") {
		body["overwrite_vault"] = true
	}
	return callAndPrintJSON(ctx, cli, sty, "workspace.import", body)
}

func callAndPrintJSON(ctx context.Context, cli *client, sty *styler, tool string, body map[string]any) int {
	payload, _ := json.Marshal(body)
	raw, err := cli.callRaw(ctx, tool, payload)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		if len(raw) > 0 {
			fmt.Fprintln(os.Stderr, string(raw))
		}
		return 1
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		fmt.Println(pretty.String())
	} else {
		fmt.Println(string(raw))
	}
	return 0
}
