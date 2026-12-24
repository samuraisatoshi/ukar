package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(base string) *client {
	return &client{base: strings.TrimRight(base, "/"), hc: &http.Client{Timeout: 5 * time.Second}}
}

func TestEnsureWorkspace_ExplicitTakesPrecedence(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	c.workspace = "EXPLICIT-WS"
	if err := c.ensureWorkspace(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.workspace != "EXPLICIT-WS" {
		t.Errorf("workspace = %q, want EXPLICIT-WS", c.workspace)
	}
	if called {
		t.Error("resolve-path must not be called when workspace is explicit")
	}
}

func TestEnsureWorkspace_ResolvesFromCwd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/tools/workspace.resolve-path") {
			http.Error(w, "unexpected", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"disambiguation_required":false,"workspace":{"ID":"acme-api"}}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	if err := c.ensureWorkspace(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.workspace != "acme-api" {
		t.Errorf("workspace = %q, want acme-api (resolved from cwd)", c.workspace)
	}
}

func TestEnsureWorkspace_UnresolvedErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"disambiguation_required":false,"workspace":null}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	err := c.ensureWorkspace(context.Background())
	if err == nil {
		t.Fatal("expected explicit error when workspace cannot be resolved, got nil")
	}
	if !strings.Contains(err.Error(), "--workspace") {
		t.Errorf("error should guide the user to --workspace/UKAR_WORKSPACE_ID, got: %v", err)
	}
	if c.workspace != "" {
		t.Errorf("workspace must stay empty when unresolved, got %q", c.workspace)
	}
}
