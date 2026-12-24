package app

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
)

// NewServer builds the ukar-core HTTP server. The optional routes callback
// receives the mux before the server starts, allowing callers (composition
// root in cmd/ukar-core) to register additional handlers without coupling the
// app package to concrete infra adapters.
//
// The /health route is always registered regardless of the routes callback.
//
// When token is non-empty, every route except GET /health requires a matching
// Bearer token (httpapi.RequireToken). An empty token leaves the server
// unauthenticated (loopback/dev mode); the composition root must fail fast
// before passing an empty token for a non-loopback bind.
// canonicalizeWorkspace resolves a raw, possibly-mis-cased workspace identity
// to its stored canonical casing, or reports ok=false when it doesn't match
// any stored workspace. A nil value disables the X-Ukar-Workspace
// canonicalization middleware (CD-UKAR-WS-ID-NORMALIZATION) entirely —
// backward-compat for callers (tests) that don't need it.
// authOpts go to RequireToken, for example httpapi.WithoutLoopbackBypass (CD-SEC-LOOPBACK-PROXY-BYPASS).
func NewServer(addr, version, token string, canonicalizeWorkspace func(ctx context.Context, raw string) (string, bool), routes func(*http.ServeMux), authOpts ...httpapi.Option) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpapi.HealthHandler(version))
	// Console login (CD-SEC-CONSOLE-LOGIN-SESSION): login is an open path and checks the token itself; logout sits
	// behind RequireToken, so it needs the session and the CSRF header.
	sessions := httpapi.NewSessionStore(time.Now)
	mux.HandleFunc("POST /auth/login", httpapi.LoginHandler(token, sessions))
	mux.HandleFunc("POST /auth/logout", httpapi.LogoutHandler(sessions))

	if routes != nil {
		routes(mux)
	}

	var handler http.Handler = mux
	// CanonicalizeWorkspaceHeader runs before RequireToken/the mux so every
	// handler downstream — kanban, cardtask, roadmap, etc., each with its own
	// effectiveWS copy — sees the workspace's real stored casing, instead of
	// requiring every one of them to individually normalize (CD-UKAR-WS-ID-NORMALIZATION).
	if canonicalizeWorkspace != nil {
		handler = httpapi.CanonicalizeWorkspaceHeader(canonicalizeWorkspace)(handler)
		// BindRequestWorkspace wraps it, so it runs first: no /tools/ call reaches a handler without a registered workspace.
		handler = httpapi.BindRequestWorkspace(canonicalizeWorkspace)(handler)
	}

	return &http.Server{
		Addr: addr,
		// StampTLSIdentity (outermost) records a verified mTLS client-cert identity
		// on the request context (EP-123 W4, CD-1275); it is a no-op for non-TLS
		// (loopback/UDS) requests. RequireToken then guards, then the workspace
		// canonicalization middleware, then the mux.
		// WithWireHeader (outermost) stamps X-Ukar-Wire: v1 on every response, a 401 included.
		Handler: httpapi.WithWireHeader(peercred.StampTLSIdentity(httpapi.RequireToken(token, append(authOpts, httpapi.WithSessions(sessions))...)(handler))),
		// ConnContext stamps kernel-verified peer credentials onto the request
		// context for connections arriving over a Unix domain socket (EP-123
		// W1b, CD-1277). TCP (loopback) connections are not UnixConns, so
		// FromConn reports OK=false and the context is left unchanged — the TCP
		// path is entirely unaffected. Downstream, peercred.AuthorizeBootstrap
		// uses this as the local trust anchor for credential re-issuance.
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if pc := peercred.FromConn(c); pc.OK {
				return peercred.WithContext(ctx, pc)
			}
			return ctx
		},
		// ReadHeaderTimeout mitigates Slowloris-style attacks (OWASP). The full
		// timeouts bound slow/stuck clients and pair with the per-body size cap.
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
