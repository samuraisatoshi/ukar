package main

// portability.go — `ukar-cli runbook export|import`: move runbook definitions between
// workspaces/instances (CD-RUNBOOK-EXPORT-IMPORT). Export writes the bundle JSON to
// stdout (redirect to a file); import reads it from --file or stdin.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// runExport calls runbook.export and prints the portable bundle JSON to stdout.
// Flags: --ids a,b,c (default all), --type <t>, --no-redact (keep secrets verbatim).
func runExport(ctx context.Context, cli *client, sty *styler, args []string) int {
	body := map[string]any{}
	if ids := flagStr(args, "--ids", ""); ids != "" {
		body["ids"] = strings.Split(ids, ",")
	}
	if t := flagStr(args, "--type", ""); t != "" {
		body["type"] = t
	}
	if hasFlag(args, "--no-redact") {
		body["redact"] = false
	}
	payload, _ := json.Marshal(body)
	raw, err := cli.callRaw(ctx, "runbook.export", payload)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		if len(raw) > 0 {
			fmt.Fprintln(os.Stderr, string(raw))
		}
		return 1
	}
	fmt.Println(string(raw))
	return 0
}

// runImport reads a bundle (from --file or stdin) and calls runbook.import, printing
// the per-runbook outcome report.
func runImport(ctx context.Context, cli *client, sty *styler, args []string) int {
	var data []byte
	var err error
	if file := flagStr(args, "--file", ""); file != "" {
		data, err = os.ReadFile(file)
	} else {
		data, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		return 1
	}
	if len(data) == 0 {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+"empty bundle (use --file <path> or pipe JSON via stdin)")
		return 2
	}
	payload, _ := json.Marshal(map[string]any{"bundle": json.RawMessage(data)})
	raw, err := cli.callRaw(ctx, "runbook.import", payload)
	if err != nil {
		fmt.Fprintln(os.Stderr, sty.Fail("error: ")+err.Error())
		if len(raw) > 0 {
			fmt.Fprintln(os.Stderr, string(raw))
		}
		return 1
	}
	fmt.Println(string(raw))
	return 0
}
