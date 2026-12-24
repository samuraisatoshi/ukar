package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// stubVaultNavSvc21 is a no-op VaultNavSvc for EP-021 smoke tests.
type stubVaultNavSvc21 struct{}

func (s *stubVaultNavSvc21) ListDocuments(_ vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return []vault.VaultDocument{}, nil
}

func (s *stubVaultNavSvc21) ListSections(_ vault.ListSectionsCmd) ([]vault.VaultSection, error) {
	return []vault.VaultSection{}, nil
}

func (s *stubVaultNavSvc21) ReadSection(_ vault.ReadSectionCmd) (*vault.VaultSection, error) {
	return &vault.VaultSection{Heading: "stub", Level: 1}, nil
}

// stubCardMeta21 satisfies kanban.CardMetadataWriter for EP-021 smoke tests.
type stubCardMeta21 struct{}

func (s *stubCardMeta21) SetMetadata(_ context.Context, _, _, _ string) error { return nil }
func (s *stubCardMeta21) GetMetadata(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

// stubCardReader21 satisfies kanban.CardReader for EP-021 smoke tests.
type stubCardReader21 struct{}

func (s *stubCardReader21) GetCard(_ context.Context, id string) (kanban.Card, error) {
	return kanban.Card{ID: id, Title: "stub"}, nil
}

func (s *stubCardReader21) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

// stubGateRepo21 satisfies kanban.GateRepo for EP-021 smoke tests.
type stubGateRepo21 struct{}

func (s *stubGateRepo21) SaveGate(_ context.Context, _ kanban.Gate) error { return nil }
func (s *stubGateRepo21) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return nil, nil
}
func (s *stubGateRepo21) ListGatesByPhase(_ context.Context, _, _ string) ([]kanban.Gate, error) {
	return nil, nil
}

// buildEP021SmokeServer registers all 6 EP-021 endpoints on a test server.
func buildEP021SmokeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlers(httpapi.KanbanIntelDeps{
		WorkspaceID: "default",
		Gates:       &stubGateRepo21{},
		CardsFactory: func(_ string) kanban.CardReader {
			return &stubCardReader21{}
		},
		MetaFactory: func(_ string) kanban.CardMetadataWriter {
			return &stubCardMeta21{}
		},
		SprintsFactory: func(_ string) kanban.SprintRepo {
			return &fakeSprintRepo{}
		},
	}).Register(mux)
	httpapi.NewVaultNavigationHandlers(&stubVaultNavSvc21{}).Register(mux)
	return httptest.NewServer(mux)
}

// TestEP021SmokeAllEndpoints verifies all 6 EP-021 endpoints return non-500.
func TestEP021SmokeAllEndpoints(t *testing.T) {
	srv := buildEP021SmokeServer(t)
	defer srv.Close()

	endpoints := []string{
		// kanban-intel (4)
		"/tools/kanban.auto-groom",
		"/tools/kanban.fast-track",
		"/tools/kanban.board-gc",
		"/tools/kanban.grooming-validate",
		// vault-navigation (2)
		"/tools/vault.inspect",
		"/tools/vault.manage",
	}

	if len(endpoints) != 6 {
		t.Fatalf("endpoint count: want 6, got %d", len(endpoints))
	}

	for _, ep := range endpoints {
		smokePost(t, srv.URL, ep)
	}
}
