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

func TestCallRaw_Retries405AsGETWithQueryAndHeaders(t *testing.T) {
	var methods []string
	var gotQuery, gotAuth, gotWS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		gotWS = r.Header.Get("X-Ukar-Workspace")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	c.token = "tok-123"
	c.workspace = "ukar"
	out, err := c.callRaw(context.Background(), "workspace.list", []byte(`{"status":"active","limit":10,"all":true}`))
	if err != nil {
		t.Fatalf("callRaw unexpected error: %v", err)
	}
	if len(methods) != 2 || methods[0] != http.MethodPost || methods[1] != http.MethodGet {
		t.Fatalf("methods=%v, want [POST GET]", methods)
	}
	if gotAuth != "Bearer tok-123" || gotWS != "ukar" {
		t.Fatalf("headers lost on GET retry: auth=%q ws=%q", gotAuth, gotWS)
	}
	if !strings.Contains(gotQuery, "status=active") || !strings.Contains(gotQuery, "limit=10") || !strings.Contains(gotQuery, "all=true") {
		t.Fatalf("unexpected query params: %q", gotQuery)
	}
	if string(out) != `{"ok":true}` {
		t.Fatalf("body=%q, want ok json", string(out))
	}
}
