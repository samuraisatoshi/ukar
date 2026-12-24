package main

import (
	"log/slog"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// Routes a web page may reach on a loopback bind; a test pins them to an exact set. Rationale: vault 11-Domain-Reference/Loopback-API-Guard.md.
var (
	// consoleOpenPaths are never checked (liveness probe).
	consoleOpenPaths = []string{"/health"}
	// consolePageExact and consolePagePrefixes are the console's static pages: host check kept, click-through allowed.
	consolePageExact    = []string{"/", "/web"}
	consolePagePrefixes = []string{"/web/"}
)

// guardAPI guards the whole API on a loopback bind; on any other bind only the terminal routes keep their guard.
// See vault 11-Domain-Reference/Loopback-API-Guard.md.
func guardAPI(next http.Handler, addr string) http.Handler {
	if !httpapi.IsLoopbackAddr(addr) {
		return guardTerminalRoutes(next, addr)
	}
	cfg := httpapi.ConsoleGuardConfigFromEnv(addr, nil)
	cfg.ProtectAll = true
	cfg.OpenPaths = consoleOpenPaths
	cfg.PageExact = consolePageExact
	cfg.PagePrefixes = consolePagePrefixes
	return httpapi.NewConsoleGuard(next, cfg)
}

// wrapEdge applies the request-edge protections in their required order: the guard outside every application
// middleware, recovery outermost.
func wrapEdge(h http.Handler, addr string, logger *slog.Logger) http.Handler {
	return httpapi.NewRecoveryMiddleware(guardAPI(h, addr), logger)
}
