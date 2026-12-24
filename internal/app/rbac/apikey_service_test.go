package rbac_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	app "github.com/samuraisatoshi/ukar/internal/app/rbac"
	domain "github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

type memAPIKeyRepo struct {
	mu     sync.Mutex
	byID   map[string]domain.APIKey
	byHash map[string]string
}

func newMemAPIKeyRepo() *memAPIKeyRepo {
	return &memAPIKeyRepo{
		byID:   make(map[string]domain.APIKey),
		byHash: make(map[string]string),
	}
}

func (m *memAPIKeyRepo) Create(_ context.Context, key domain.APIKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.byID[key.ID] = key
	m.byHash[key.KeyHash] = key.ID
	return nil
}

func (m *memAPIKeyRepo) FindByHash(_ context.Context, hash string) (domain.APIKey, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byHash[hash]
	if !ok {
		return domain.APIKey{}, false, nil
	}
	return m.byID[id], true, nil
}

func (m *memAPIKeyRepo) List(_ context.Context) ([]domain.APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.APIKey, 0, len(m.byID))
	for _, k := range m.byID {
		out = append(out, k)
	}
	return out, nil
}

func (m *memAPIKeyRepo) Revoke(_ context.Context, id string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.byID[id]
	if !ok || k.RevokedAt != nil {
		return false, nil
	}
	t := at
	k.RevokedAt = &t
	m.byID[id] = k
	return true, nil
}

func (m *memAPIKeyRepo) TouchLastUsed(_ context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.byID[id]
	if !ok {
		return nil
	}
	t := at
	k.LastUsedAt = &t
	m.byID[id] = k
	return nil
}

func TestAPIKeyLifecycleAndScopes(t *testing.T) {
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	repo := newMemAPIKeyRepo()
	svc := app.NewAPIKeyService(repo, func() time.Time { return now })

	issued, err := svc.Create(context.Background(), app.CreateAPIKeyRequest{
		Name:              "tailscale-laptop",
		AllowedWorkspaces: []string{"ukar", "UKAR"},
		AllowedProfiles:   []string{"core", "code"},
		TTLDays:           7,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !strings.HasPrefix(issued.Key, "ukar_live_") {
		t.Fatalf("unexpected raw key prefix: %q", issued.Key)
	}
	if len(issued.Record.AllowedWorkspaces) != 1 {
		t.Fatalf("expected deduped workspaces, got %v", issued.Record.AllowedWorkspaces)
	}
	rawJSON, err := json.Marshal(issued.Record)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), issued.Record.KeyHash) || strings.Contains(string(rawJSON), "key_hash") {
		t.Fatalf("KeyHash leaked in JSON: %s", rawJSON)
	}

	claims, err := svc.Validate(context.Background(), issued.Key)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !claims.AllowsWorkspace("UKAR") || claims.AllowsWorkspace("other") {
		t.Fatalf("workspace scope mismatch for %+v", claims)
	}
	if !claims.AllowsProfile("core") || claims.AllowsProfile("infra") {
		t.Fatalf("profile scope mismatch for %+v", claims)
	}

	// Expiry check.
	now = now.Add(8 * 24 * time.Hour)
	if _, err := svc.Validate(context.Background(), issued.Key); !errors.Is(err, domain.ErrAPIKeyExpired) {
		t.Fatalf("expected ErrAPIKeyExpired, got %v", err)
	}

	// Revocation check.
	now = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	ok, err := svc.Revoke(context.Background(), issued.Record.ID)
	if err != nil || !ok {
		t.Fatalf("Revoke = (%v, %v), want (true, nil)", ok, err)
	}
	if _, err := svc.Validate(context.Background(), issued.Key); !errors.Is(err, domain.ErrAPIKeyRevoked) {
		t.Fatalf("expected ErrAPIKeyRevoked, got %v", err)
	}
	if _, err := svc.Validate(context.Background(), "ukar_live_wrong"); !errors.Is(err, domain.ErrAPIKeyInvalid) {
		t.Fatalf("expected ErrAPIKeyInvalid, got %v", err)
	}
}
