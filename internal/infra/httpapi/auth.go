package httpapi

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// isLoopbackRequest reports whether the request came from the loopback interface.
// MCP servers and local tooling always call via 127.0.0.1 — they bypass token
// auth even when a network token is configured, so local dev stays friction-free.
// A request with a forwarding header came through a proxy, so it is not loopback (CD-SEC-LOOPBACK-PROXY-BYPASS).
func isLoopbackRequest(r *http.Request) bool {
	if isForwarded(r) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

const bearerPrefix = "Bearer "

// unauthenticatedExact lists paths that skip the token by exact match: the liveness probe,
// the console login (which checks the token itself, CD-SEC-CONSOLE-LOGIN-SESSION), and the
// bare SPA entry redirects "/" and "/web" -> "/web/" (ADR-017).
var unauthenticatedExact = []string{"/", "/web", "/health", "/auth/login"}

// unauthenticatedPrefixes lists the static file prefixes that skip the token (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
// A /ui/ page or API route that reads or changes data is not here. Rationale: vault 12-Scope-Docs/CD-SEC-UI-ROUTES-TOKEN-BYPASS.md.
var unauthenticatedPrefixes = []string{"/web/", "/ui/assets/"}

// isOpenPath tells if a raw request path skips the token. A path with a dot segment or an empty segment never does.
func isOpenPath(p string) bool {
	if strings.Contains(p, "//") || strings.Contains(p, "/./") || strings.Contains(p, "/../") ||
		strings.HasSuffix(p, "/.") || strings.HasSuffix(p, "/..") {
		return false
	}
	for _, exact := range unauthenticatedExact {
		if p == exact {
			return true
		}
	}
	for _, prefix := range unauthenticatedPrefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func isOpenRequest(method, p string) bool {
	if (p == "/" || p == "/web") && method != http.MethodGet && method != http.MethodHead {
		return false
	}
	return isOpenPath(p)
}

// RequireToken returns middleware that enforces a Bearer token on every request
// except paths in unauthenticatedExact (exact match) or unauthenticatedPrefixes
// (prefix match).
//
// When token is empty the middleware is a no-op — this is the loopback/dev mode.
// The composition root is responsible for failing fast when a token is
// mandatory (i.e. a non-loopback bind); see IsLoopbackAddr. The comparison is
// constant-time to avoid leaking the token via timing.
//
// WithSessions also lets in a console session cookie; an unsafe method then needs the CSRF header. A request with an
// Authorization header is judged by that header alone, never by the cookie (CD-SEC-CONSOLE-LOGIN-SESSION).
//
// A request with a forwarding header is never loopback, and with an empty token it gets 403. WithoutLoopbackBypass
// turns off the bypass for all requests (CD-SEC-LOOPBACK-PROXY-BYPASS).
func RequireToken(token string, opts ...Option) func(http.Handler) http.Handler {
	var cfg authConfig
	for _, o := range opts {
		o(&cfg)
	}
	return func(next http.Handler) http.Handler {
		if token == "" && cfg.apiKeys == nil {
			return refuseForwarded(next)
		}
		want := []byte(token)
		hasStatic := token != ""
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isOpenRequest(r.Method, r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			rawBearer, hasAuth := extractBearerToken(r)
			// Loopback bypass: unauthenticated local callers stay open, while an
			// explicit Authorization header is always validated so scoped keys work locally.
			if !cfg.noLoopbackBypass && isLoopbackRequest(r) && !hasAuth {
				next.ServeHTTP(w, r)
				return
			}
			if hasAuth || cfg.sessions == nil {
				if hasStatic && subtle.ConstantTimeCompare([]byte(rawBearer), want) == 1 {
					ctx := WithAPIKeyClaims(r.Context(), rbac.APIKeyClaims{IsAdmin: true})
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if cfg.apiKeys != nil && rawBearer != "" {
					if claims, err := cfg.apiKeys.Validate(r.Context(), rawBearer); err == nil {
						if !claims.IsAdmin && !isMCPProfilePath(r.URL.Path) {
							writeError(w, http.StatusForbidden, "rbac: MCP API keys are only authorized for /mcp/{profile} endpoints")
							return
						}
						next.ServeHTTP(w, r.WithContext(WithAPIKeyClaims(r.Context(), claims)))
						return
					}
				}
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			switch checkSession(cfg.sessions, r) {
			case 0:
				next.ServeHTTP(w, r)
			case http.StatusForbidden:
				writeError(w, http.StatusForbidden, "missing or wrong "+CSRFHeader+" header")
			default:
				writeError(w, http.StatusUnauthorized, "unauthorized")
			}
		})
	}
}

// IsLoopbackAddr reports whether addr binds only the loopback interface. A bare
// ":8080" (host omitted) binds all interfaces and is therefore NOT loopback.
// Used by the composition root to require an auth token for non-loopback binds.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
