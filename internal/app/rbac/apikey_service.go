package rbac

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

const apiKeyPrefix = "ukar_live_"

// CreateAPIKeyRequest configures a new persistent MCP API key.
type CreateAPIKeyRequest struct {
	Name              string
	AllowedWorkspaces []string
	AllowedProfiles   []string
	TTLDays           int
}

// IssuedAPIKey pairs the one-time raw key secret with its stored record.
type IssuedAPIKey struct {
	Key    string      `json:"key"`
	Record rbac.APIKey `json:"record"`
}

// APIKeyService manages creation, listing, revocation, and validation of API keys.
type APIKeyService struct {
	repo  rbac.APIKeyRepository
	clock func() time.Time
}

// NewAPIKeyService constructs an APIKeyService backed by repo.
func NewAPIKeyService(repo rbac.APIKeyRepository, clock func() time.Time) *APIKeyService {
	if clock == nil {
		clock = time.Now
	}
	return &APIKeyService{repo: repo, clock: clock}
}

// Create generates a hashed API key, persists it, and returns the raw key once.
func (s *APIKeyService) Create(ctx context.Context, req CreateAPIKeyRequest) (IssuedAPIKey, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return IssuedAPIKey{}, fmt.Errorf("rbac: api key name is required")
	}
	if req.TTLDays < 0 {
		return IssuedAPIKey{}, fmt.Errorf("rbac: ttl_days must be non-negative")
	}
	secret, err := randomHex(32)
	if err != nil {
		return IssuedAPIKey{}, fmt.Errorf("rbac: generate api key secret: %w", err)
	}
	idHex, err := randomHex(8)
	if err != nil {
		return IssuedAPIKey{}, fmt.Errorf("rbac: generate api key id: %w", err)
	}
	rawKey := apiKeyPrefix + secret
	now := s.clock().UTC()
	var expiresAt *time.Time
	if req.TTLDays > 0 {
		exp := now.Add(time.Duration(req.TTLDays) * 24 * time.Hour)
		expiresAt = &exp
	}
	rec := rbac.APIKey{
		ID:                "key_" + idHex,
		Name:              name,
		KeyPrefix:         rawKey[:16],
		KeyHash:           hashToken(rawKey),
		AllowedWorkspaces: normalizeList(req.AllowedWorkspaces),
		AllowedProfiles:   normalizeList(req.AllowedProfiles),
		CreatedAt:         now,
		ExpiresAt:         expiresAt,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return IssuedAPIKey{}, fmt.Errorf("rbac: persist api key: %w", err)
	}
	return IssuedAPIKey{Key: rawKey, Record: rec}, nil
}

// List returns stored API key metadata without hashes or secrets.
func (s *APIKeyService) List(ctx context.Context) ([]rbac.APIKey, error) {
	return s.repo.List(ctx)
}

// Revoke marks an API key revoked by id. Returns false if missing or already revoked.
func (s *APIKeyService) Revoke(ctx context.Context, id string) (bool, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return false, fmt.Errorf("rbac: api key id is required")
	}
	return s.repo.Revoke(ctx, trimmed, s.clock().UTC())
}

// Validate checks rawToken against stored hashes, revocation, and expiry.
func (s *APIKeyService) Validate(ctx context.Context, rawToken string) (rbac.APIKeyClaims, error) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return rbac.APIKeyClaims{}, rbac.ErrAPIKeyInvalid
	}
	rec, found, err := s.repo.FindByHash(ctx, hashToken(trimmed))
	if err != nil {
		return rbac.APIKeyClaims{}, fmt.Errorf("rbac: lookup api key: %w", err)
	}
	if !found {
		return rbac.APIKeyClaims{}, rbac.ErrAPIKeyInvalid
	}
	if rec.RevokedAt != nil {
		return rbac.APIKeyClaims{}, rbac.ErrAPIKeyRevoked
	}
	now := s.clock().UTC()
	if rec.ExpiresAt != nil && !now.Before(*rec.ExpiresAt) {
		return rbac.APIKeyClaims{}, rbac.ErrAPIKeyExpired
	}
	_ = s.repo.TouchLastUsed(ctx, rec.ID, now)
	return rbac.APIKeyClaims{
		KeyID:             rec.ID,
		Name:              rec.Name,
		AllowedWorkspaces: append([]string(nil), rec.AllowedWorkspaces...),
		AllowedProfiles:   append([]string(nil), rec.AllowedProfiles...),
	}, nil
}

func normalizeList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		k := strings.ToLower(v)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, v)
	}
	return out
}
