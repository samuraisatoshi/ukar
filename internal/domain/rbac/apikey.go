package rbac

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Sentinel errors for persistent MCP API key authentication and authorization.
var (
	ErrAPIKeyInvalid     = errors.New("rbac: invalid api key")
	ErrAPIKeyRevoked     = errors.New("rbac: api key revoked")
	ErrAPIKeyExpired     = errors.New("rbac: api key expired")
	ErrAPIKeyScopeDenied = errors.New("rbac: api key scope denied")
)

// APIKey represents a persistent hashed API key stored in PostgreSQL.
type APIKey struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	KeyPrefix         string     `json:"key_prefix"`
	KeyHash           string     `json:"-"`
	AllowedWorkspaces []string   `json:"allowed_workspaces"`
	AllowedProfiles   []string   `json:"allowed_profiles"`
	CreatedAt         time.Time  `json:"created_at"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt        *time.Time `json:"last_used_at,omitempty"`
}

// APIKeyClaims describes the authenticated principal attached to a request context.
type APIKeyClaims struct {
	KeyID             string
	Name              string
	AllowedWorkspaces []string
	AllowedProfiles   []string
	IsAdmin           bool
}

type apiKeyClaimsCtxKey struct{}

// WithAPIKeyClaims attaches authenticated API key claims to ctx.
func WithAPIKeyClaims(ctx context.Context, claims APIKeyClaims) context.Context {
	return context.WithValue(ctx, apiKeyClaimsCtxKey{}, claims)
}

// APIKeyClaimsFromContext returns API key claims attached to ctx, if present.
func APIKeyClaimsFromContext(ctx context.Context) (APIKeyClaims, bool) {
	claims, ok := ctx.Value(apiKeyClaimsCtxKey{}).(APIKeyClaims)
	return claims, ok
}

// AllowsWorkspace reports whether claims grant access to workspaceID.
func (c APIKeyClaims) AllowsWorkspace(workspaceID string) bool {
	if c.IsAdmin || len(c.AllowedWorkspaces) == 0 {
		return true
	}
	want := strings.TrimSpace(workspaceID)
	if want == "" {
		return false
	}
	for _, ws := range c.AllowedWorkspaces {
		if strings.EqualFold(strings.TrimSpace(ws), want) {
			return true
		}
	}
	return false
}

// AllowsProfile reports whether claims grant access to an MCP profile.
func (c APIKeyClaims) AllowsProfile(profile string) bool {
	if c.IsAdmin || len(c.AllowedProfiles) == 0 {
		return true
	}
	want := strings.TrimSpace(profile)
	if want == "" {
		return false
	}
	for _, p := range c.AllowedProfiles {
		if strings.EqualFold(strings.TrimSpace(p), want) {
			return true
		}
	}
	return false
}

// APIKeyRepository persists hashed MCP API keys.
type APIKeyRepository interface {
	Create(ctx context.Context, key APIKey) error
	FindByHash(ctx context.Context, hash string) (APIKey, bool, error)
	List(ctx context.Context) ([]APIKey, error)
	Revoke(ctx context.Context, id string, at time.Time) (bool, error)
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
}
