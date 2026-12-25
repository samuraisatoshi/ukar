package workerfactory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

type memSecretStore struct {
	data map[domain.FactoryID]string
}

func newMemSecretStore() *memSecretStore {
	return &memSecretStore{data: make(map[domain.FactoryID]string)}
}

func (m *memSecretStore) Get(id domain.FactoryID) (string, error) {
	if v, ok := m.data[id]; ok {
		return v, nil
	}
	return "", domain.ErrSecretNotFound
}
func (m *memSecretStore) Set(id domain.FactoryID, val string) error {
	m.data[id] = val
	return nil
}
func (m *memSecretStore) Delete(id domain.FactoryID) error {
	delete(m.data, id)
	return nil
}

func TestResolveRoute_DualModeAndFailClosed(t *testing.T) {
	req := domain.WorkerRequest{
		WorkspaceID: "ukar",
		GitRoot:     "/repo/ukar",
		RunID:       "r1",
		WorkerID:    "w1",
		Branch:      "feat/w1",
	}

	// Default -> native harness subagent.
	rt, err := ResolveRoute(req, domain.FactoryStatus{})
	if err != nil || rt.Factory != domain.FactoryNative || rt.AuthMode != domain.AuthNone {
		t.Fatalf("expected native default, got %+v err=%v", rt, err)
	}

	// Local auth + ACP -> acp_stdio preferred.
	grokReq := req
	grokReq.Factory = domain.FactoryGrok
	rt, err = ResolveRoute(grokReq, domain.FactoryStatus{
		ID: domain.FactoryGrok, HasLocalCLI: true, LocalAuthReady: true, SupportsACP: true,
	})
	if err != nil || rt.AuthMode != domain.AuthACPStdio {
		t.Fatalf("expected acp_stdio, got %+v err=%v", rt, err)
	}

	// API key only (no CLI) -> api_key_sdk.
	gemReq := req
	gemReq.Factory = domain.FactoryGemini
	rt, err = ResolveRoute(gemReq, domain.FactoryStatus{
		ID: domain.FactoryGemini, HasLocalCLI: false, APIKeyConfigured: true, SupportsSDK: true,
	})
	if err != nil || rt.AuthMode != domain.AuthAPIKeySDK {
		t.Fatalf("expected api_key_sdk, got %+v err=%v", rt, err)
	}

	// Missing workspace fails closed.
	bad := req
	bad.WorkspaceID = ""
	if _, err := ResolveRoute(bad, domain.FactoryStatus{}); err == nil {
		t.Fatal("expected error without workspace_id")
	}

	// Missing both auth modes fails closed.
	if _, err := ResolveRoute(gemReq, domain.FactoryStatus{ID: domain.FactoryGemini, SupportsSDK: true}); !errors.Is(err, domain.ErrNoAuthConfigured) {
		t.Fatalf("expected ErrNoAuthConfigured, got %v", err)
	}
}

func TestSDKClients_PureGoWithScopedMCPToken(t *testing.T) {
	var seenXAIAuth, seenMCPURL, seenGemKey string

	xaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenXAIAuth = r.Header.Get("Authorization")
		var body struct {
			Tools []struct {
				Type          string `json:"type"`
				ServerURL     string `json:"server_url"`
				Authorization string `json:"authorization"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Tools) > 0 && body.Tools[0].Type == "mcp" && body.Tools[0].Authorization == "Bearer ukar_bot_123" {
			seenMCPURL = body.Tools[0].ServerURL
		}
		_, _ = w.Write([]byte(`{"output_text":"OK_XAI"}`))
	}))
	defer xaiSrv.Close()

	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenGemKey = r.Header.Get("x-goog-api-key")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"OK_GEM"}]}}]}`))
	}))
	defer gemSrv.Close()

	gw := MCPGatewayConfig{ServerURL: "http://127.0.0.1:6583/mcp/v1/stream", BotToken: "ukar_bot_123", Label: "ukar"}
	out, err := (&XAIResponsesClient{BaseURL: xaiSrv.URL, APIKey: "xai-key", HTTPClient: xaiSrv.Client()}).RunTurn(context.Background(), "grok-4", "ping", gw)
	if err != nil || !strings.Contains(out, "OK_XAI") || seenXAIAuth != "Bearer xai-key" || seenMCPURL != gw.ServerURL {
		t.Fatalf("xai failed: out=%q err=%v auth=%q url=%q", out, err, seenXAIAuth, seenMCPURL)
	}
	out, err = (&GeminiAPIClient{BaseURL: gemSrv.URL, APIKey: "gem-key", HTTPClient: gemSrv.Client()}).RunTurn(context.Background(), "gemini-2.5-pro", "ping", gw)
	if err != nil || !strings.Contains(out, "OK_GEM") || seenGemKey != "gem-key" {
		t.Fatalf("gemini failed: out=%q err=%v key=%q", out, err, seenGemKey)
	}
}

func TestProber_MasksAPIKeysAndDetectsStates(t *testing.T) {
	secrets := newMemSecretStore()
	_ = secrets.Set(domain.FactoryGemini, "secret-gem-9876")
	p := &Prober{
		Secrets: secrets,
		LookBin: func(string) (string, error) { return "", os.ErrNotExist },
	}
	gemDesc, _ := FindDescriptor(domain.FactoryGemini)
	st := p.ProbeOne(context.Background(), gemDesc)
	if st.State != domain.StateReadyAPIKey || st.KeyMasked != "***" || st.KeyFingerprint != "...9876" {
		t.Fatalf("unexpected gemini status: %+v", st)
	}
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), "secret-gem-9876") {
		t.Fatalf("raw API key leaked in FactoryStatus JSON: %s", string(raw))
	}
}

func TestProber_LocalAuthChecksForClaudeOpenCodeCodex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	p := &Prober{
		HomeDir: home,
		LookBin: func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
	}
	for _, id := range []domain.FactoryID{domain.FactoryClaude, domain.FactoryOpenCode, domain.FactoryCodex} {
		desc, _ := FindDescriptor(id)
		if st := p.ProbeOne(context.Background(), desc); st.State != domain.StateLoginRequired || st.LocalAuthReady {
			t.Fatalf("%s without auth marker: expected login_required, got %+v", id, st)
		}
	}
	for _, rel := range []string{".claude.json", ".local/share/opencode/auth.json", ".codex/auth.json"} {
		full := home + "/" + rel
		if err := os.MkdirAll(full[:strings.LastIndex(full, "/")], 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []domain.FactoryID{domain.FactoryClaude, domain.FactoryOpenCode, domain.FactoryCodex} {
		desc, _ := FindDescriptor(id)
		if st := p.ProbeOne(context.Background(), desc); st.State != domain.StateReadyLocalAuth || !st.LocalAuthReady {
			t.Fatalf("%s with auth marker: expected ready_local_auth, got %+v", id, st)
		}
	}

	// Regression: allowExec=true runs grok whoami even when home is non-empty; allowExec=false skips it.
	fakeGrok := home + "/fake-grok.sh"
	if err := os.WriteFile(fakeGrok, []byte("#!/bin/sh\necho 'Logged in'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !checkLocalAuth(context.Background(), home, true, "grok", fakeGrok) {
		t.Fatal("expected grok whoami fallback to run when allowExec=true even with non-empty home")
	}
	if checkLocalAuth(context.Background(), home, false, "grok", fakeGrok) {
		t.Fatal("expected grok whoami fallback to be skipped when allowExec=false")
	}
}

func TestSDKClients_FailClosedWithoutBotTokenAndNoGeminiLeak(t *testing.T) {
	var seenBody string
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf strings.Builder
		var raw json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&raw)
		buf.Write(raw)
		seenBody = buf.String()
		_, _ = w.Write([]byte(`{"candidates":[]}`))
	}))
	defer gemSrv.Close()

	noTok := MCPGatewayConfig{ServerURL: "http://127.0.0.1:6583/mcp/v1/stream"}
	if _, err := (&XAIResponsesClient{APIKey: "k"}).RunTurn(context.Background(), "grok-4", "hi", noTok); err == nil {
		t.Fatal("expected xai error when gateway url is set without bot token")
	}
	if _, err := (&GeminiAPIClient{BaseURL: gemSrv.URL, APIKey: "k", HTTPClient: gemSrv.Client()}).RunTurn(context.Background(), "gemini-2.5-pro", "hi", noTok); err == nil {
		t.Fatal("expected gemini error when gateway url is set without bot token")
	}
	gw := MCPGatewayConfig{ServerURL: "http://127.0.0.1:6583/mcp/v1/stream", BotToken: "ukar_bot_secret"}
	if _, err := (&GeminiAPIClient{BaseURL: gemSrv.URL, APIKey: "k", HTTPClient: gemSrv.Client()}).RunTurn(context.Background(), "gemini-2.5-pro", "hi", gw); err != nil {
		t.Fatalf("unexpected gemini error: %v", err)
	}
	if strings.Contains(seenBody, "ukar_bot_secret") {
		t.Fatalf("gemini prompt body leaked bot token: %s", seenBody)
	}
}
