package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
	releasegovinfra "github.com/samuraisatoshi/ukar/internal/infra/releasegov"
)

func runPreflight(args []string) int {
	fs := flag.NewFlagSet("preflight", flag.ContinueOnError)
	dir := fs.String("dir", ".", "repository root directory")
	ws := fs.String("workspace", "", "workspace id (defaults to directory basename)")
	base := fs.String("base", "", "base commit or ref for range diff scan")
	head := fs.String("head", "HEAD", "head commit or ref")
	addr := fs.String("addr", preflightDefaultAddr(), "ukar-core HTTP base URL")
	offline := fs.Bool("offline", false, "run pure-Go checks without calling ukar-core")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preflight: resolve dir: %v\n", err)
		return 1
	}
	workspaceID := strings.TrimSpace(*ws)
	if workspaceID == "" {
		workspaceID = filepath.Base(absDir)
	}

	if !*offline {
		receipt, reachable, err := callOnlinePreflight(*addr, workspaceID, *base, *head)
		if reachable {
			if err != nil {
				fmt.Fprintf(os.Stderr, "preflight failed: %v\n", err)
				return 1
			}
			return printReceipt(receipt)
		}
		fmt.Fprintf(os.Stderr, "preflight: ukar-core unreachable at %s; using offline checks\n", *addr)
	}

	receipt, err := runOfflinePreflight(absDir, workspaceID, *base, *head)
	if err != nil {
		fmt.Fprintf(os.Stderr, "preflight offline failed: %v\n", err)
		return 1
	}
	return printReceipt(receipt)
}

func preflightDefaultAddr() string {
	if v := strings.TrimSpace(os.Getenv("UKAR_CORE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://127.0.0.1:6583"
}

func callOnlinePreflight(addr, workspaceID, baseRef, headRef string) (releasegov.PreflightReceipt, bool, error) {
	body, _ := json.Marshal(map[string]string{
		"workspace_id": workspaceID,
		"base_ref":     baseRef,
		"head_ref":     headRef,
	})
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(strings.TrimRight(addr, "/")+"/tools/release.preflight", "application/json", bytes.NewReader(body))
	if err != nil {
		return releasegov.PreflightReceipt{}, false, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return releasegov.PreflightReceipt{}, true, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var receipt releasegov.PreflightReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return releasegov.PreflightReceipt{}, true, fmt.Errorf("decode receipt: %w", err)
	}
	return receipt, true, nil
}

type offlineParser struct{}

func (offlineParser) ParsePolicy(raw []byte) (releasegov.Policy, error) {
	p, err := (releasegovinfra.YAMLPolicyParser{}).ParsePolicy(raw)
	if err != nil {
		return releasegov.Policy{}, err
	}
	p.RequireSecSurface = false
	p.RequireStackVerify = false
	return p, nil
}

func runOfflinePreflight(absDir, workspaceID, baseRef, headRef string) (releasegov.PreflightReceipt, error) {
	svc, err := releasegovapp.NewService(releasegovapp.Deps{
		Inspector: releasegovinfra.NewGitInspector(func(_ context.Context, _ string) (string, error) { return absDir, nil }),
		Parser:    offlineParser{},
		Receipts:  releasegovinfra.NewMemoryReceiptStore(),
	})
	if err != nil {
		return releasegov.PreflightReceipt{}, err
	}
	return svc.Preflight(context.Background(), releasegovapp.PreflightRequest{
		WorkspaceID: workspaceID,
		BaseRef:     baseRef,
		HeadRef:     headRef,
	})
}

func printReceipt(r releasegov.PreflightReceipt) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(r)
	if r.Verdict == releasegov.VerdictPass {
		return 0
	}
	return 1
}
