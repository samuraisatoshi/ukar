package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

var rbacToolRoutes = []string{
	"/tools/rbac.policy-show",
	"/tools/rbac.policy-audit",
	"/tools/rbac.policy-validate",
	"/tools/rbac.policy-update",
}

func rbacServer(t *testing.T, svc *rbacapp.RbacService) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewRbacHandlers(rbacDeps(svc)).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// A nil service must reach the handlers as a nil interface, not a typed nil.
func TestRbacDeps_NilServiceLeavesInterfaceNil(t *testing.T) {
	if got := rbacDeps(nil); got.Svc != nil {
		t.Fatalf("Svc = %#v, want a nil interface so the disabled branch is reachable", got.Svc)
	}
}

// Real composition-root wiring with RBAC unconfigured: every endpoint answers disabled.
func TestRbacWiring_UnconfiguredServesDisabledOnEveryEndpoint(t *testing.T) {
	srv := rbacServer(t, nil)
	for _, route := range rbacToolRoutes {
		t.Run(route, func(t *testing.T) {
			resp, err := http.Post(srv.URL+route, "application/json", strings.NewReader(`{"newContent":"x","description":"y"}`))
			if err != nil {
				t.Fatalf("POST %s: %v (connection dropped by a panic)", route, err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
			}
			if !strings.Contains(string(body), `"status":"disabled"`) {
				t.Fatalf("body = %s, want the disabled status", body)
			}
		})
	}
}
