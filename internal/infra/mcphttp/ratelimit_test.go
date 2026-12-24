package mcphttp_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestRateLimiterTokenBucket(t *testing.T) {
	now := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	rl := mcphttp.NewRateLimiter(60, 2, func() time.Time { return now }) // 1 req/sec, burst 2

	if ok, _ := rl.Allow("k-a"); !ok {
		t.Fatal("first token should pass")
	}
	if ok, _ := rl.Allow("k-a"); !ok {
		t.Fatal("second token should pass")
	}
	if ok, retry := rl.Allow("k-a"); ok || retry < 1 {
		t.Fatalf("third token should deny with retry >= 1, got ok=%v retry=%d", ok, retry)
	}
	// Key B is isolated from Key A.
	if ok, _ := rl.Allow("k-b"); !ok {
		t.Fatal("key B must be unaffected by key A exhaustion")
	}
	// Advance 1 second: 1 token refills for Key A.
	now = now.Add(time.Second)
	if ok, _ := rl.Allow("k-a"); !ok {
		t.Fatal("expected token refill after 1s")
	}
	// Disabled limiter allows everything.
	if disabled := mcphttp.NewRateLimiter(0, 1, nil); disabled != nil {
		t.Fatal("expected nil limiter when rpm=0")
	}
}

func TestMCPRateLimitAndAuditRedaction(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	srv := mcphttp.NewServer(cat, apppolicy.NewService(apppolicy.Options{}), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
	}))
	srv.Logger = logger
	srv.Limiter = mcphttp.NewRateLimiter(60, 2, func() time.Time { return now })

	mux := http.NewServeMux()
	srv.Register(mux)

	const secret = "ukar_live_super_secret_token_value_12345"
	keyA := rbac.APIKeyClaims{KeyID: "key-grokbot", AllowedProfiles: []string{"core"}, AllowedWorkspaces: []string{"ukar"}}
	keyB := rbac.APIKeyClaims{KeyID: "key-geminitasks", AllowedProfiles: []string{"core"}, AllowedWorkspaces: []string{"ukar"}}
	admin := rbac.APIKeyClaims{IsAdmin: true}

	call := func(claims *rbac.APIKeyClaims, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/mcp/core", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("X-Forwarded-Host", "my-mac.tailnet.ts.net")
		if claims != nil {
			req = req.WithContext(httpapi.WithAPIKeyClaims(req.Context(), *claims))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if rec := call(&keyA, ping); rec.Code != http.StatusOK {
		t.Fatalf("req 1 = %d", rec.Code)
	}
	if rec := call(&keyA, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"healthcheck","arguments":{}}}`); rec.Code != http.StatusOK {
		t.Fatalf("req 2 = %d", rec.Code)
	}
	denied := call(&keyA, ping)
	if denied.Code != http.StatusTooManyRequests || denied.Header().Get("Retry-After") == "" {
		t.Fatalf("req 3 = %d retry=%q, want 429 with Retry-After", denied.Code, denied.Header().Get("Retry-After"))
	}
	// Key B, admin, and loopback bypass Key A's exhausted bucket.
	if rec := call(&keyB, ping); rec.Code != http.StatusOK {
		t.Fatalf("keyB = %d, want 200", rec.Code)
	}
	if rec := call(&admin, ping); rec.Code != http.StatusOK {
		t.Fatalf("admin = %d, want 200", rec.Code)
	}
	if rec := call(nil, ping); rec.Code != http.StatusOK {
		t.Fatalf("loopback = %d, want 200", rec.Code)
	}

	logs := logBuf.String()
	if strings.Contains(logs, secret) {
		t.Fatal("audit log leaked raw API key secret!")
	}
	for _, want := range []string{`"msg":"mcp_audit"`, `"key_id":"key-grokbot"`, `"profile":"core"`, `"tool":"healthcheck"`, `"status":429`} {
		if !strings.Contains(logs, want) {
			t.Errorf("audit log missing %s; logs=%s", want, logs)
		}
	}
}
