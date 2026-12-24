package httpapi

import (
	"fmt"
	"net/http"
)

// Proxy detection for the loopback bypass (CD-SEC-LOOPBACK-PROXY-BYPASS). Scope doc:
// obsidian-vault/12-Scope-Docs/CD-SEC-LOOPBACK-PROXY-BYPASS.md.

// LoopbackBypassEnv set to "off" turns off the loopback bypass. Use it behind a proxy that adds no forwarding header.
const LoopbackBypassEnv = "UKAR_LOOPBACK_BYPASS"

// forwardingHeaders are the headers that a proxy adds. Their presence, also with an empty value, marks a request as
// proxied. No client IP is read from them: a client that adds one only loses its own bypass.
var forwardingHeaders = []string{
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip",
	"Cf-Connecting-Ip", "True-Client-Ip",
}

// isForwarded tells if r carries a forwarding header.
func isForwarded(r *http.Request) bool {
	for _, h := range forwardingHeaders {
		if len(r.Header.Values(h)) > 0 {
			return true
		}
	}
	return false
}

// WithoutLoopbackBypass makes RequireToken check every request, loopback too. The composition root must refuse it
// with an empty token, because RequireToken then has no token to check.
func WithoutLoopbackBypass() Option {
	return func(c *authConfig) { c.noLoopbackBypass = true }
}

// refuseForwarded guards the dev mode with no API token: a loopback caller stays open, and a proxied request gets
// 403, because a proxy would expose the API with no auth. Open paths stay open.
func refuseForwarded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isForwarded(r) && !isOpenPath(r.URL.Path) {
			writeError(w, http.StatusForbidden, "proxied request refused: ukar-core has no API token; set UKAR_API_TOKEN")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// LoopbackBypassOptions parses the value of LoopbackBypassEnv. "" and "on" keep the bypass. "off" turns it off, and
// needs a non-empty API token. Any other value is an error, so a typo never leaves the bypass on by mistake.
func LoopbackBypassOptions(value, token string) ([]Option, error) {
	switch value {
	case "", "on":
		return nil, nil
	case "off":
		if token == "" {
			return nil, fmt.Errorf("%s=off needs UKAR_API_TOKEN: with no token every request would be refused", LoopbackBypassEnv)
		}
		return []Option{WithoutLoopbackBypass()}, nil
	default:
		return nil, fmt.Errorf("%s must be on or off, got %q", LoopbackBypassEnv, value)
	}
}
