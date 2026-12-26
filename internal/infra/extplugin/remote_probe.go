package extplugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

const mcpProtocolVersion = "2025-03-26"

// parseCommandSpec splits a command string of optional KEY=VAL prefixes followed
// by executable and args without invoking a shell.
func parseCommandSpec(raw string) (envPairs []string, bin string, args []string, err error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return nil, "", nil, fmt.Errorf("empty command specification")
	}
	i := 0
	for i < len(fields) && strings.Contains(fields[i], "=") && !strings.HasPrefix(fields[i], "/") && !strings.HasPrefix(fields[i], ".") {
		k, _, ok := strings.Cut(fields[i], "=")
		if !ok || k == "" || !isEnvKey(k) {
			break
		}
		envPairs = append(envPairs, fields[i])
		i++
	}
	if i >= len(fields) {
		return nil, "", nil, fmt.Errorf("command specification has no executable")
	}
	return envPairs, fields[i], fields[i+1:], nil
}

func isEnvKey(k string) bool {
	for idx, r := range k {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9' && idx > 0) || r == '_') {
			return false
		}
	}
	return k != ""
}

func mergedPluginEnv(extra []string) []string {
	env := cleanEnv()
	if v, ok := os.LookupEnv("MANS_MCP_MODE"); ok {
		env = append(env, "MANS_MCP_MODE="+v)
	}
	return append(env, extra...)
}

func probeCapabilitiesMCPStdio(ctx context.Context, cmdSpec, capURI string) (domain.Capabilities, string, error) {
	if strings.TrimSpace(capURI) == "" {
		return domain.Capabilities{}, "", fmt.Errorf("capabilities_uri is required for mcp-stdio probe")
	}
	envExtra, bin, args, err := parseCommandSpec(cmdSpec)
	if err != nil {
		return domain.Capabilities{}, "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...) //nolint:gosec // direct argv, no shell
	cmd.Env = mergedPluginEnv(envExtra)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("open mcp stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return domain.Capabilities{}, "", fmt.Errorf("open mcp stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("start mcp probe: %w", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	br := bufio.NewReaderSize(stdout, 64*1024)
	initReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "ukar-probe", "version": "1.0.0"},
		},
	}
	if err := writeJSONLine(stdin, initReq); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("send mcp initialize: %w", err)
	}
	if _, err := readJSONLine(br); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("read mcp initialize: %w", err)
	}
	capReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "resources/read",
		"params":  map[string]any{"uri": capURI},
	}
	if err := writeJSONLine(stdin, capReq); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("send capabilities read: %w", err)
	}
	rawLine, err := readJSONLine(br)
	if err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("read capabilities response: %w", err)
	}
	var rpcResp struct {
		Result struct {
			Contents []struct {
				Text string `json:"text"`
			} `json:"contents"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rawLine, &rpcResp); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("decode capabilities rpc: %w", err)
	}
	if rpcResp.Error != nil {
		return domain.Capabilities{}, "", fmt.Errorf("mcp error: %s", rpcResp.Error.Message)
	}
	if len(rpcResp.Result.Contents) == 0 {
		return domain.Capabilities{}, "", fmt.Errorf("empty capabilities contents")
	}
	var caps domain.Capabilities
	if err := json.Unmarshal([]byte(rpcResp.Result.Contents[0].Text), &caps); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("parse capabilities JSON: %w", err)
	}
	return caps, bin, nil
}

func probeCapabilitiesHTTP(ctx context.Context, baseURL, capPath string) (domain.Capabilities, string, error) {
	url := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if url == "" {
		return domain.Capabilities{}, "", fmt.Errorf("empty http url")
	}
	if p := strings.TrimSpace(capPath); p != "" {
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		url += p
	}
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return domain.Capabilities{}, "", err
	}
	client := &http.Client{Timeout: probeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("http capabilities probe: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return domain.Capabilities{}, "", fmt.Errorf("http capabilities probe status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return domain.Capabilities{}, "", err
	}
	var caps domain.Capabilities
	if err := json.Unmarshal(body, &caps); err != nil {
		return domain.Capabilities{}, "", fmt.Errorf("parse http capabilities JSON: %w", err)
	}
	return caps, url, nil
}

func decoratePluginStatus(desc domain.PluginDescriptor, st domain.PluginStatus) domain.PluginStatus {
	enabled := false
	if desc.EnableEnvVar != "" {
		val := strings.TrimSpace(os.Getenv(desc.EnableEnvVar))
		enabled = val == "1" || strings.EqualFold(val, "true") || strings.EqualFold(val, desc.Name)
	}
	st.Enabled = enabled
	switch st.State {
	case "installed":
		if desc.EnableEnvVar != "" && !enabled {
			st.Suggestion = fmt.Sprintf("Optional plugin %s %s is available; set %s=%s to enable it.", desc.Name, st.Version, desc.EnableEnvVar, desc.Name)
		}
	case "not_installed":
		if desc.InstallHint != "" {
			st.Suggestion = fmt.Sprintf("Ukar runs fully standalone without %s. %s", desc.Name, desc.InstallHint)
		} else {
			st.Suggestion = fmt.Sprintf("Ukar runs fully standalone without optional plugin %s.", desc.Name)
		}
	}
	return st
}

func writeJSONLine(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	_, err = w.Write(raw)
	return err
}

func readJSONLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, err
	}
	return line, nil
}
