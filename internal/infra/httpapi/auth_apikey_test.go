package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

type stubKeyValidator struct {
	keys map[string]rbac.APIKeyClaims
	errs map[string]error
}

func (s *stubKeyValidator) Validate(_ context.Context, rawToken string) (rbac.APIKeyClaims, error) {
	if err, ok := s.errs[rawToken]; ok {
		return rbac.APIKeyClaims{}, err
	}
	if c, ok := s.keys[rawToken]; ok {
		return c, nil
	}
	return rbac.APIKeyClaims{}, rbac.ErrAPIKeyInvalid
}

func TestRequireTokenWithAPIKeys(t *testing.T) {
	validator := &stubKeyValidator{
		keys: map[string]rbac.APIKeyClaims{
			"ukar_live_ok": {
				KeyID:             "key_1",
				Name:              "laptop",
				AllowedWorkspaces: []string{"ukar"},
				AllowedProfiles:   []string{"core"},
			},
		},
		errs: map[string]error{
			"ukar_live_revoked": rbac.ErrAPIKeyRevoked,
			"ukar_live_expired": rbac.ErrAPIKeyExpired,
		},
	}

	var gotClaims rbac.APIKeyClaims
	var hasClaims bool
	handler := httpapi.RequireToken("static-admin", httpapi.WithAPIKeyValidator(validator))(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotClaims, hasClaims = httpapi.APIKeyClaimsFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}),
	)

	send := func(remote, forwarded, auth string) int {
		gotClaims = rbac.APIKeyClaims{}
		hasClaims = false
		req := httptest.NewRequest(http.MethodPost, "/mcp/core", nil)
		req.RemoteAddr = remote
		if forwarded != "" {
			req.Header.Set("X-Forwarded-For", forwarded)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send("127.0.0.1:5000", "", ""); code != http.StatusOK || hasClaims {
		t.Fatalf("loopback unauth = (%d, hasClaims=%v)", code, hasClaims)
	}
	if code := send("127.0.0.1:5000", "", "Bearer ukar_live_ok"); code != http.StatusOK || !hasClaims || gotClaims.KeyID != "key_1" {
		t.Fatalf("loopback valid api key = (%d, %+v)", code, gotClaims)
	}
	if code := send("127.0.0.1:5000", "", "Bearer bad"); code != http.StatusUnauthorized {
		t.Fatalf("loopback bad api key = %d, want 401", code)
	}
	if code := send("127.0.0.1:5000", "100.64.0.2", ""); code != http.StatusUnauthorized {
		t.Fatalf("proxied missing key = %d, want 401", code)
	}
	if code := send("127.0.0.1:5000", "100.64.0.2", "Bearer ukar_live_ok"); code != http.StatusOK || !hasClaims || gotClaims.KeyID != "key_1" {
		t.Fatalf("proxied valid api key = (%d, %+v)", code, gotClaims)
	}
	if code := send("127.0.0.1:5000", "100.64.0.2", "Bearer static-admin"); code != http.StatusOK || !hasClaims || !gotClaims.IsAdmin {
		t.Fatalf("proxied static admin = (%d, %+v)", code, gotClaims)
	}
	if code := send("100.64.0.10:5000", "", "Bearer ukar_live_revoked"); code != http.StatusUnauthorized {
		t.Fatalf("revoked key = %d, want 401", code)
	}
	if code := send("100.64.0.10:5000", "", "Bearer ukar_live_expired"); code != http.StatusUnauthorized {
		t.Fatalf("expired key = %d, want 401", code)
	}
	if code := send("127.0.0.1:5000", "", "Basic dGVzdA=="); code != http.StatusUnauthorized {
		t.Fatalf("non-Bearer auth scheme = %d, want 401", code)
	}
	if code := send("100.64.0.10:5000", "", "Basic dGVzdA=="); code != http.StatusUnauthorized {
		t.Fatalf("remote non-Bearer auth scheme = %d, want 401", code)
	}
}

type stubAPIKeyManager struct {
	created int
	listed  int
	revoked int
}

func (s *stubAPIKeyManager) Create(_ context.Context, _ rbacapp.CreateAPIKeyRequest) (rbacapp.IssuedAPIKey, error) {
	s.created++
	return rbacapp.IssuedAPIKey{Record: rbac.APIKey{ID: "key_new", Name: "n"}, Key: "ukar_live_new"}, nil
}

func (s *stubAPIKeyManager) List(_ context.Context) ([]rbac.APIKey, error) {
	s.listed++
	return []rbac.APIKey{}, nil
}

func (s *stubAPIKeyManager) Revoke(_ context.Context, _ string) (bool, error) {
	s.revoked++
	return true, nil
}

func TestScopedAPIKeyPathRestrictionAndAdminHandlers(t *testing.T) {
	validator := &stubKeyValidator{
		keys: map[string]rbac.APIKeyClaims{
			"ukar_live_scoped": {
				KeyID:             "key_scoped",
				Name:              "scoped",
				AllowedWorkspaces: []string{"ukar"},
				AllowedProfiles:   []string{"core", "security"},
			},
		},
	}
	mgr := &stubAPIKeyManager{}
	mux := http.NewServeMux()
	httpapi.NewAPIKeyHandlers(mgr).Register(mux)
	mux.HandleFunc("POST /tools/kanban.card-list", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /mcp/core", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /mcp/v1/stream", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := httpapi.RequireToken("static-admin", httpapi.WithAPIKeyValidator(validator))(mux)
	call := func(path, auth, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:5000"
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := call("/mcp/core", "Bearer ukar_live_scoped", `{}`); code != http.StatusOK {
		t.Fatalf("scoped key on /mcp/core = %d, want 200", code)
	}
	if code := call("/mcp/v1/stream", "Bearer ukar_live_scoped", `{}`); code != http.StatusForbidden {
		t.Fatalf("scoped key on /mcp/v1/stream = %d, want 403", code)
	}
	if code := call("/tools/kanban.card-list", "Bearer ukar_live_scoped", `{}`); code != http.StatusForbidden {
		t.Fatalf("scoped key on /tools/kanban.card-list = %d, want 403", code)
	}
	if code := call("/tools/security.api-key-create", "Bearer ukar_live_scoped", `{"name":"x"}`); code != http.StatusForbidden {
		t.Fatalf("scoped key on api-key-create = %d, want 403", code)
	}
	if code := call("/tools/security.api-key-create", "Bearer static-admin", `{"name":"x"}`); code != http.StatusOK {
		t.Fatalf("admin token on api-key-create = %d, want 200", code)
	}

	// Defense in depth: direct handler call (e.g. via /mcp/security dispatch) denies non-admin claims.
	direct := func(path, body string, claims *rbac.APIKeyClaims) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if claims != nil {
			req = req.WithContext(httpapi.WithAPIKeyClaims(req.Context(), *claims))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	nonAdmin := &rbac.APIKeyClaims{KeyID: "key_scoped", AllowedProfiles: []string{"security"}, IsAdmin: false}
	admin := &rbac.APIKeyClaims{IsAdmin: true}
	for _, tc := range []struct{ path, body string }{
		{"/tools/security.api-key-create", `{"name":"x"}`},
		{"/tools/security.api-key-list", `{}`},
		{"/tools/security.api-key-revoke", `{"id":"key_1"}`},
	} {
		if code := direct(tc.path, tc.body, nonAdmin); code != http.StatusForbidden {
			t.Fatalf("direct non-admin %s = %d, want 403", tc.path, code)
		}
		if code := direct(tc.path, tc.body, admin); code != http.StatusOK {
			t.Fatalf("direct admin %s = %d, want 200", tc.path, code)
		}
		if code := direct(tc.path, tc.body, nil); code != http.StatusOK {
			t.Fatalf("direct loopback dev %s = %d, want 200", tc.path, code)
		}
	}
}
