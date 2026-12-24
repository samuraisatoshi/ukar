package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// APIKeyValidator validates a bearer API key and returns its scope claims.
type APIKeyValidator interface {
	Validate(ctx context.Context, rawToken string) (rbac.APIKeyClaims, error)
}

// WithAPIKeyValidator configures persistent API key authentication on RequireToken.
func WithAPIKeyValidator(v APIKeyValidator) Option {
	return func(c *authConfig) { c.apiKeys = v }
}

type apiKeyClaimsCtxKey struct{}

// WithAPIKeyClaims attaches authenticated API key claims to ctx.
func WithAPIKeyClaims(ctx context.Context, claims rbac.APIKeyClaims) context.Context {
	return context.WithValue(ctx, apiKeyClaimsCtxKey{}, claims)
}

// APIKeyClaimsFromContext returns API key claims attached to ctx, if present.
func APIKeyClaimsFromContext(ctx context.Context) (rbac.APIKeyClaims, bool) {
	claims, ok := ctx.Value(apiKeyClaimsCtxKey{}).(rbac.APIKeyClaims)
	return claims, ok
}

func extractBearerToken(r *http.Request) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return "", false
	}
	if !strings.HasPrefix(auth, bearerPrefix) {
		// Reject malformed schemes with 401 and prevent loopback bypass.
		return "", true
	}
	return strings.TrimSpace(strings.TrimPrefix(auth, bearerPrefix)), true
}

func isMCPProfilePath(p string) bool {
	if strings.Contains(p, "..") {
		return false
	}
	rest, ok := strings.CutPrefix(p, "/mcp/")
	if !ok || rest == "" {
		return false
	}
	// Accept only single-segment /mcp/{profile}; exclude /mcp/v1/stream and nested paths.
	return !strings.Contains(rest, "/")
}
