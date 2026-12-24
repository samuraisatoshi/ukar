package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
)

type remoteProbeStep struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Status int    `json:"status,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type remoteProbeReport struct {
	OK            bool              `json:"ok"`
	URL           string            `json:"url"`
	Profile       string            `json:"profile"`
	HealthVersion string            `json:"health_version,omitempty"`
	MCPVersion    string            `json:"mcp_version,omitempty"`
	ToolCount     int               `json:"tool_count"`
	SessionClosed bool              `json:"session_closed"`
	KeyPrefix     string            `json:"key_prefix,omitempty"`
	Steps         []remoteProbeStep `json:"steps"`
	Error         string            `json:"error,omitempty"`
}

func runRemoteProbe(args []string) int {
	return runRemoteProbeTo(args, os.Stdout, os.Stderr)
}

func runRemoteProbeTo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("remote-probe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	baseURL := fs.String("url", "", "base URL of ukar-core (for example https://host.ts.net)")
	key := fs.String("key", "", "optional Bearer API key (redacted in output)")
	profile := fs.String("profile", "core", "MCP profile to probe")
	workspace := fs.String("workspace", "", "optional X-Ukar-Workspace header")
	timeout := fs.Duration("timeout", 15*time.Second, "per-request timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cleanURL := strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	if cleanURL == "" || (!strings.HasPrefix(cleanURL, "http://") && !strings.HasPrefix(cleanURL, "https://")) {
		fmt.Fprintln(stderr, "usage: ukar-core remote-probe --url <http(s)://host> [--key <token>] [--profile core] [--workspace <ws>] [--timeout 15s]")
		return 2
	}
	cleanProfile := strings.TrimSpace(*profile)
	if cleanProfile == "" {
		cleanProfile = "core"
	}

	report := executeRemoteProbe(context.Background(), cleanURL, cleanProfile, strings.TrimSpace(*key), strings.TrimSpace(*workspace), *timeout)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fmt.Fprintf(stderr, "encode report failed: %v\n", err)
		return 1
	}
	if !report.OK {
		return 1
	}
	return 0
}

func redactKeyPrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 14 {
		return trimmed[:min(4, len(trimmed))] + "..."
	}
	return trimmed[:14] + "..."
}

func executeRemoteProbe(ctx context.Context, baseURL, profile, apiKey, workspace string, timeout time.Duration) remoteProbeReport {
	report := remoteProbeReport{
		URL:       baseURL,
		Profile:   profile,
		KeyPrefix: redactKeyPrefix(apiKey),
		Steps:     make([]remoteProbeStep, 0, 4),
	}
	client := &http.Client{Timeout: timeout}
	fail := func(step string, status int, msg string) remoteProbeReport {
		safeMsg := msg
		if apiKey != "" {
			safeMsg = strings.ReplaceAll(safeMsg, apiKey, "[REDACTED]")
		}
		if len(safeMsg) > 512 {
			safeMsg = safeMsg[:512] + "..."
		}
		report.Steps = append(report.Steps, remoteProbeStep{Name: step, OK: false, Status: status, Detail: safeMsg})
		report.Error = fmt.Sprintf("%s: %s", step, safeMsg)
		return report
	}

	applyHeaders := func(req *http.Request) {
		req.Header.Set("Accept", "application/json, text/event-stream")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		if workspace != "" {
			req.Header.Set("X-Ukar-Workspace", workspace)
		}
	}

	// 1. GET /health
	hReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return fail("health", 0, err.Error())
	}
	hResp, err := client.Do(hReq)
	if err != nil {
		return fail("health", 0, err.Error())
	}
	hBody, _ := io.ReadAll(io.LimitReader(hResp.Body, 1<<20))
	hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		return fail("health", hResp.StatusCode, strings.TrimSpace(string(hBody)))
	}
	var hJSON struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(hBody, &hJSON)
	report.HealthVersion = hJSON.Version
	report.Steps = append(report.Steps, remoteProbeStep{Name: "health", OK: true, Status: hResp.StatusCode, Detail: hJSON.Version})

	mcpURL := baseURL + "/mcp/" + profile

	// 2. POST /mcp/{profile} initialize
	initPayload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"ukar-remote-probe","version":%q}}}`, mcphttp.ProtocolVersion, version)
	iReq, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewBufferString(initPayload))
	if err != nil {
		return fail("initialize", 0, err.Error())
	}
	iReq.Header.Set("Content-Type", "application/json")
	applyHeaders(iReq)
	iResp, err := client.Do(iReq)
	if err != nil {
		return fail("initialize", 0, err.Error())
	}
	iBody, _ := io.ReadAll(io.LimitReader(iResp.Body, 2<<20))
	iResp.Body.Close()
	if iResp.StatusCode != http.StatusOK {
		return fail("initialize", iResp.StatusCode, strings.TrimSpace(string(iBody)))
	}
	sid := strings.TrimSpace(iResp.Header.Get("Mcp-Session-Id"))
	var iJSON struct {
		Result struct {
			ServerInfo struct {
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(iBody, &iJSON); err != nil {
		return fail("initialize", iResp.StatusCode, "invalid JSON response")
	}
	if iJSON.Error != nil {
		return fail("initialize", iResp.StatusCode, iJSON.Error.Message)
	}
	report.MCPVersion = iJSON.Result.ServerInfo.Version
	report.Steps = append(report.Steps, remoteProbeStep{Name: "initialize", OK: true, Status: iResp.StatusCode, Detail: report.MCPVersion})

	cleanupSession := func() {
		if sid == "" {
			return
		}
		cReq, cErr := http.NewRequestWithContext(ctx, http.MethodDelete, mcpURL, nil)
		if cErr != nil {
			return
		}
		applyHeaders(cReq)
		cReq.Header.Set("Mcp-Session-Id", sid)
		if cResp, dErr := client.Do(cReq); dErr == nil {
			cResp.Body.Close()
		}
	}

	// 3. POST /mcp/{profile} tools/list
	lReq, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewBufferString(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	if err != nil {
		cleanupSession()
		return fail("tools/list", 0, err.Error())
	}
	lReq.Header.Set("Content-Type", "application/json")
	applyHeaders(lReq)
	if sid != "" {
		lReq.Header.Set("Mcp-Session-Id", sid)
	}
	lResp, err := client.Do(lReq)
	if err != nil {
		cleanupSession()
		return fail("tools/list", 0, err.Error())
	}
	lBody, _ := io.ReadAll(io.LimitReader(lResp.Body, 8<<20))
	lResp.Body.Close()
	if lResp.StatusCode != http.StatusOK {
		cleanupSession()
		return fail("tools/list", lResp.StatusCode, strings.TrimSpace(string(lBody)))
	}
	var lJSON struct {
		Result struct {
			Tools []json.RawMessage `json:"tools"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(lBody, &lJSON); err != nil {
		cleanupSession()
		return fail("tools/list", lResp.StatusCode, "invalid JSON response")
	}
	if lJSON.Error != nil {
		cleanupSession()
		return fail("tools/list", lResp.StatusCode, lJSON.Error.Message)
	}
	report.ToolCount = len(lJSON.Result.Tools)
	report.Steps = append(report.Steps, remoteProbeStep{Name: "tools/list", OK: true, Status: lResp.StatusCode, Detail: fmt.Sprintf("%d tools", report.ToolCount)})

	// 4. DELETE /mcp/{profile}
	dReq, err := http.NewRequestWithContext(ctx, http.MethodDelete, mcpURL, nil)
	if err != nil {
		return fail("session/delete", 0, err.Error())
	}
	applyHeaders(dReq)
	if sid != "" {
		dReq.Header.Set("Mcp-Session-Id", sid)
	}
	dResp, err := client.Do(dReq)
	if err != nil {
		return fail("session/delete", 0, err.Error())
	}
	dBody, _ := io.ReadAll(io.LimitReader(dResp.Body, 1<<20))
	dResp.Body.Close()
	if dResp.StatusCode != http.StatusOK {
		return fail("session/delete", dResp.StatusCode, strings.TrimSpace(string(dBody)))
	}
	report.SessionClosed = true
	report.Steps = append(report.Steps, remoteProbeStep{Name: "session/delete", OK: true, Status: dResp.StatusCode, Detail: "closed"})
	report.OK = true
	return report
}
