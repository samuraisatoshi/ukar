package extplugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

func writeFakeMCPServer(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-mcp.py")
	if err := os.WriteFile(path, []byte("#!/usr/bin/env python3\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseCommandSpec(t *testing.T) {
	env, bin, args, err := parseCommandSpec("FOO=bar BAZ=1 /usr/bin/env python3 -u srv.py")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(env) != 2 || env[0] != "FOO=bar" || env[1] != "BAZ=1" {
		t.Fatalf("unexpected env: %+v", env)
	}
	if bin != "/usr/bin/env" || len(args) != 3 || args[2] != "srv.py" {
		t.Fatalf("unexpected bin/args: %q %+v", bin, args)
	}
	if _, _, _, err := parseCommandSpec("ONLY=env"); err == nil {
		t.Fatal("expected error when no executable is present")
	}
}

func TestRemoteProbe_MCPStdioAndHTTPAndSuggestions(t *testing.T) {
	desc := domain.PluginDescriptor{
		Name:             "mans",
		Binary:           "mans-node",
		EnvBin:           "UKAR_TEST_MANS_BIN",
		EnvMCPCmd:        "UKAR_TEST_MANS_MCP_CMD",
		EnvHTTPURL:       "UKAR_TEST_MANS_HTTP_URL",
		CapabilitiesURI:  "mans://capabilities",
		CapabilitiesPath: "/v1/capabilities",
		EnableEnvVar:     "UKAR_TEST_EPISODIC_ENABLE",
		MinVersion:       "0.13.0",
		RequiredFeatures: []string{"episodic_memory", "mans.ukar.memory.v1"},
		InstallHint:      "Install MANS >= 0.13.0",
	}

	r := NewExecRunner(func(string) (string, error) { return "", os.ErrNotExist })

	// 1. Not installed -> standalone suggestion + install hint.
	t.Setenv("UKAR_TEST_MANS_BIN", "")
	t.Setenv("UKAR_TEST_MANS_MCP_CMD", "")
	t.Setenv("UKAR_TEST_MANS_HTTP_URL", "")
	t.Setenv("UKAR_TEST_EPISODIC_ENABLE", "")
	st := r.ProbeStatus(context.Background(), desc)
	if st.State != "not_installed" || st.Enabled || !strings.Contains(st.Suggestion, "standalone") {
		t.Fatalf("unexpected not_installed status: %+v", st)
	}

	// 2. HTTP probe -> installed, disabled -> suggests enabling.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/capabilities" {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write([]byte(`{"name":"mans","version":"0.13.0","transports":["streamable-http"],"features":["episodic_memory","mans.ukar.memory.v1"]}`))
	}))
	defer srv.Close()
	t.Setenv("UKAR_TEST_MANS_HTTP_URL", srv.URL)
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "installed" || st.Transport != "http" || st.Enabled || !strings.Contains(st.Suggestion, "UKAR_TEST_EPISODIC_ENABLE=mans") {
		t.Fatalf("unexpected http installed status: %+v", st)
	}

	// 3. Enabled via env -> Enabled=true and no enable suggestion.
	t.Setenv("UKAR_TEST_EPISODIC_ENABLE", "mans")
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "installed" || !st.Enabled || st.Suggestion != "" {
		t.Fatalf("unexpected enabled status: %+v", st)
	}

	// 4. MCP stdio probe takes precedence over HTTP when configured.
	t.Setenv("UKAR_TEST_EPISODIC_ENABLE", "")
	fake := writeFakeMCPServer(t, `
import json, sys
for line in sys.stdin:
    req = json.loads(line)
    if req.get("method") == "initialize":
        resp = {"jsonrpc":"2.0","id":req["id"],"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"mans","version":"0.13.1"}}}
    elif req.get("method") == "resources/read":
        cap = {"name":"mans","version":"0.13.1","transports":["stdio"],"features":["episodic_memory","mans.ukar.memory.v1"]}
        resp = {"jsonrpc":"2.0","id":req["id"],"result":{"contents":[{"uri":"mans://capabilities","text":json.dumps(cap)}]}}
    else:
        resp = {"jsonrpc":"2.0","id":req["id"],"error":{"code":-32601,"message":"unknown"}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`)
	t.Setenv("UKAR_TEST_MANS_MCP_CMD", "FAKE_MODE=1 "+fake)
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "installed" || st.Transport != "mcp-stdio" || st.Version != "0.13.1" {
		t.Fatalf("unexpected mcp-stdio status: %+v", st)
	}
}

func TestLoadDescriptors_IncludesOptionalMans(t *testing.T) {
	descs, err := LoadDescriptors(filepath.Join("..", "..", "..", "config", "external-plugins.yaml"))
	if err != nil {
		t.Fatalf("LoadDescriptors failed: %v", err)
	}
	found := false
	for _, d := range descs {
		if d.Name == "mans" {
			found = true
			if d.MinVersion != "0.13.0" || d.EnvMCPCmd == "" || d.EnvHTTPURL == "" {
				t.Fatalf("unexpected mans descriptor: %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("mans descriptor missing from config/external-plugins.yaml: %+v", descs)
	}
}
