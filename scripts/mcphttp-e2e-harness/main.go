// Command mcphttp-e2e-harness starts a temporary Streamable HTTP MCP server
// over ephemeral loopback for real TypeScript SDK end-to-end tests.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app"
	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

const scopedKey = "ukar_live_e2e_scoped"

type stubKeys struct{}

func (stubKeys) Validate(_ context.Context, raw string) (rbac.APIKeyClaims, error) {
	if raw == scopedKey {
		return rbac.APIKeyClaims{
			KeyID:             "key_e2e",
			Name:              "e2e-scoped",
			AllowedWorkspaces: []string{"ukar"},
			AllowedProfiles:   []string{"core"},
		}, nil
	}
	return rbac.APIKeyClaims{}, rbac.ErrAPIKeyInvalid
}

type memRefs struct {
	mu   sync.Mutex
	puts int
}

func (m *memRefs) Put(_ context.Context, _, _, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.puts++
	return fmt.Sprintf("ref:art:e2e-%d", m.puts), nil
}

func main() {
	cat, err := catalog.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "catalog load failed: %v\n", err)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(1)
	}
	addr := ln.Addr().String()
	canon := func(_ context.Context, raw string) (string, bool) {
		if strings.EqualFold(strings.TrimSpace(raw), "ukar") {
			return "ukar", true
		}
		return "", false
	}
	pol := apppolicy.NewService(apppolicy.Options{
		Setting: domainpolicy.SettingLean,
		Refs:    &memRefs{},
	})

	srv := app.NewServer(addr, "e2e", "", canon, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /tools/healthcheck", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		mux.HandleFunc("POST /tools/kanban.card-list", func(w http.ResponseWriter, _ *http.Request) {
			items := make([]map[string]any, 40)
			for i := range items {
				items[i] = map[string]any{"id": fmt.Sprintf("CD-%d", i), "title": "sample card"}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		})
		mux.HandleFunc("POST /tools/kanban.next-step", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Intent":"review","work_type":"feature","Blocked":false}`))
		})
		mux.HandleFunc("POST /tools/kanban.agent-context-resolve", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"workspace": r.Header.Get(httpapi.WorkspaceHeaderName), "ok": true})
		})

		var pipeline http.Handler = mux
		pipeline = httpapi.CanonicalizeWorkspaceHeader(canon)(pipeline)
		pipeline = httpapi.BindRequestWorkspace(canon)(pipeline)
		mcpSrv := mcphttp.NewServer(cat, pol, pipeline)
		mcpSrv.KeepaliveInterval = 10 * time.Second
		mcpSrv.Register(mux)
	}, httpapi.WithAPIKeyValidator(stubKeys{}))

	cfg := httpapi.ConsoleGuardConfig{Addr: addr, ProtectAll: true, OpenPaths: []string{"/health"}}
	srv.Handler = httpapi.NewConsoleGuard(srv.Handler, cfg)

	go func() {
		_ = srv.Serve(ln)
	}()
	fmt.Printf("READY http://%s\n", addr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
