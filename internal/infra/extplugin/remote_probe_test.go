package extplugin

import (
	"context"
	"net"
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

func startUnixHTTPServer(t *testing.T, handler http.Handler) string {
	t.Helper()
	// Use a short /tmp dir to stay under the 104-byte macOS sun_path limit for AF_UNIX sockets.
	dir, err := os.MkdirTemp("/tmp", "ukar-mans-*")
	if err != nil {
		t.Fatalf("mkdtemp for unix socket: %v", err)
	}
	sockPath := filepath.Join(dir, "p2.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("listen unix %s: %v", sockPath, err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
		_ = os.RemoveAll(dir)
	})
	return sockPath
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

func TestRemoteProbe_MCPStdioUnixHTTPAndSuggestions(t *testing.T) {
	desc := domain.PluginDescriptor{
		Name:             "mans",
		Binary:           "mans-node",
		EnvBin:           "UKAR_TEST_MANS_BIN",
		EnvMCPCmd:        "UKAR_TEST_MANS_MCP_CMD",
		EnvUnixSocket:    "UKAR_TEST_MANS_UNIX_SOCK",
		EnvHTTPURL:       "UKAR_TEST_MANS_HTTP_URL",
		EnvAuthToken:     "UKAR_TEST_MANS_TOKEN",
		EnvAuthTokenFile: "UKAR_TEST_MANS_TOKEN_FILE",
		CapabilitiesURI:  "mans://capabilities",
		CapabilitiesPath: "/v1/capabilities",
		EnableEnvVar:     "UKAR_TEST_EPISODIC_ENABLE",
		MinVersion:       "0.13.0",
		RequiredFeatures: []string{"episodic_memory", "mans.ukar.memory.v1"},
		InstallHint:      "Install MANS >= 0.14.0 Plane 2",
	}

	r := NewExecRunner(func(string) (string, error) { return "", os.ErrNotExist })

	// 1. Not installed -> standalone suggestion + install hint.
	t.Setenv("UKAR_TEST_MANS_BIN", "")
	t.Setenv("UKAR_TEST_MANS_MCP_CMD", "")
	t.Setenv("UKAR_TEST_MANS_UNIX_SOCK", "")
	t.Setenv("UKAR_TEST_MANS_HTTP_URL", "")
	t.Setenv("UKAR_TEST_MANS_TOKEN", "")
	t.Setenv("UKAR_TEST_MANS_TOKEN_FILE", "")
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

	// 4. AF_UNIX Plane 2 probe with Bearer auth takes precedence over HTTP.
	const wantToken = "plane2-test-bearer-token-0123456789abcdef"
	unixSock := startUnixHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+wantToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.URL.Path != "/v1/capabilities" {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write([]byte(`{"name":"mans","version":"0.14.0","transports":["streamable-http","stdio"],"features":["episodic_memory","mans.ukar.memory.v1"]}`))
	}))
	t.Setenv("UKAR_TEST_MANS_UNIX_SOCK", unixSock)

	// Missing token -> fail-open state=error.
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "error" || st.Transport != "af-unix" || !strings.Contains(st.Detail, "401") {
		t.Fatalf("expected fail-open 401 af-unix error status, got: %+v", st)
	}

	// Valid token via token file -> installed v0.14.0 over af-unix.
	tokFile := filepath.Join(t.TempDir(), "partner-mcp.token")
	if err := os.WriteFile(tokFile, []byte(wantToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UKAR_TEST_MANS_TOKEN_FILE", tokFile)
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "installed" || st.Transport != "af-unix" || st.Version != "0.14.0" {
		t.Fatalf("unexpected af-unix installed status: %+v", st)
	}

	// 5. MCP stdio probe takes precedence over AF_UNIX and HTTP when configured.
	t.Setenv("UKAR_TEST_EPISODIC_ENABLE", "")
	fake := writeFakeMCPServer(t, `
import json, sys
for line in sys.stdin:
    req = json.loads(line)
    if req.get("method") == "initialize":
        resp = {"jsonrpc":"2.0","id":req["id"],"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"mans","version":"0.14.0"}}}
    elif req.get("method") == "resources/read":
        cap = {"name":"mans","version":"0.14.0","transports":["stdio"],"features":["episodic_memory","mans.ukar.memory.v1"]}
        resp = {"jsonrpc":"2.0","id":req["id"],"result":{"contents":[{"uri":"mans://capabilities","text":json.dumps(cap)}]}}
    else:
        resp = {"jsonrpc":"2.0","id":req["id"],"error":{"code":-32601,"message":"unknown"}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`)
	t.Setenv("UKAR_TEST_MANS_MCP_CMD", "FAKE_MODE=1 "+fake)
	st = r.ProbeStatus(context.Background(), desc)
	if st.State != "installed" || st.Transport != "mcp-stdio" || st.Version != "0.14.0" {
		t.Fatalf("unexpected mcp-stdio status: %+v", st)
	}
}

func TestLoadDescriptors_IncludesOptionalMansPlane2(t *testing.T) {
	descs, err := LoadDescriptors(filepath.Join("..", "..", "..", "config", "external-plugins.yaml"))
	if err != nil {
		t.Fatalf("LoadDescriptors failed: %v", err)
	}
	found := false
	for _, d := range descs {
		if d.Name == "mans" {
			found = true
			if d.MinVersion != "0.13.0" || d.EnvMCPCmd == "" || d.EnvUnixSocket == "" || d.EnvHTTPURL == "" || d.EnvAuthToken == "" {
				t.Fatalf("unexpected mans descriptor: %+v", d)
			}
			if d.DefaultHTTPURL != "http://127.0.0.1:8788" {
				t.Fatalf("expected Plane 2 default_http_url 127.0.0.1:8788, got %q", d.DefaultHTTPURL)
			}
			if len(d.ContractIDs) < 4 {
				t.Fatalf("expected all 3 MANS registered contract IDs plus schema, got %+v", d.ContractIDs)
			}
		}
	}
	if !found {
		t.Fatalf("mans descriptor missing from config/external-plugins.yaml: %+v", descs)
	}
}
