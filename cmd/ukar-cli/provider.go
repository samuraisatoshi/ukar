package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func cmdProvider(args []string) int {
	if len(args) == 0 {
		providerUsage()
		return 2
	}
	ctx := context.Background()
	cli := newClient()
	if ws := strings.TrimSpace(flagStrOpt(args[1:], "--workspace", "")); ws != "" {
		cli.workspace = ws
	}

	switch args[0] {
	case "list":
		return runProviderList(ctx, cli)
	case "configure":
		return runProviderConfigure(ctx, cli, args[1:])
	case "test":
		return runProviderTest(ctx, cli, args[1:])
	case "revoke":
		return runProviderRevoke(ctx, cli, args[1:])
	case "-h", "--help", "help":
		providerUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown provider subcommand: %s\n", args[0])
		providerUsage()
		return 2
	}
}

func providerUsage() {
	fmt.Print(`ukar-cli provider — Manage worker factories, OS keyring API keys, and workspace routing

Usage:
  ukar-cli provider list [--workspace <id>]
  ukar-cli provider configure [--workspace <id>] [--factory <id>] [--api-key-stdin] [--default-factory <id>] [--reviewer-factory <id>] [--auth-mode <mode>]
  ukar-cli provider test --factory <id>
  ukar-cli provider revoke --factory <id>
`)
}

func runProviderList(ctx context.Context, cli *client) int {
	rawURL := cli.base + "/tools/provider.list"
	if cli.workspace != "" {
		rawURL += "?workspace_id=" + url.QueryEscape(cli.workspace)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if cli.token != "" {
		req.Header.Set("Authorization", "Bearer "+cli.token)
	}
	if cli.workspace != "" {
		req.Header.Set("X-Ukar-Workspace", cli.workspace)
	}
	resp, err := cli.hc.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		fmt.Fprintf(os.Stderr, "provider.list HTTP %d: %s\n", resp.StatusCode, strings.TrimSpace(string(raw)))
		return 1
	}
	var obj any
	if json.Unmarshal(raw, &obj) == nil {
		printJSON(obj)
	} else {
		fmt.Println(string(raw))
	}
	return 0
}

func runProviderConfigure(ctx context.Context, cli *client, args []string) int {
	payload := map[string]any{}
	if cli.workspace != "" {
		payload["workspace_id"] = cli.workspace
	}
	if f := strings.TrimSpace(flagStrOpt(args, "--factory", "")); f != "" {
		payload["factory"] = f
	}
	if df := strings.TrimSpace(flagStrOpt(args, "--default-factory", "")); df != "" {
		payload["default_factory"] = df
	}
	if rf := strings.TrimSpace(flagStrOpt(args, "--reviewer-factory", "")); rf != "" {
		payload["reviewer_factory"] = rf
	}
	if am := strings.TrimSpace(flagStrOpt(args, "--auth-mode", "")); am != "" {
		payload["preferred_auth"] = am
	}
	if hasFlag(args, "--api-key-stdin") {
		key, err := readSecretFromReader(os.Stdin)
		if err != nil || key == "" {
			fmt.Fprintln(os.Stderr, "failed to read API key from stdin")
			return 2
		}
		payload["api_key"] = key
	}
	var out map[string]any
	if err := cli.call(ctx, "provider.configure", payload, &out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	printJSON(out)
	return 0
}

func runProviderTest(ctx context.Context, cli *client, args []string) int {
	fac := strings.TrimSpace(flagStrOpt(args, "--factory", ""))
	if fac == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli provider test --factory <id>")
		return 2
	}
	var out map[string]any
	if err := cli.call(ctx, "provider.test", map[string]any{"factory": fac}, &out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	printJSON(out)
	if ok, _ := out["ok"].(bool); !ok {
		return 1
	}
	return 0
}

func runProviderRevoke(ctx context.Context, cli *client, args []string) int {
	fac := strings.TrimSpace(flagStrOpt(args, "--factory", ""))
	if fac == "" {
		fmt.Fprintln(os.Stderr, "usage: ukar-cli provider revoke --factory <id>")
		return 2
	}
	var out map[string]any
	if err := cli.call(ctx, "provider.revoke", map[string]any{"factory": fac}, &out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	printJSON(out)
	return 0
}

func readSecretFromReader(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
