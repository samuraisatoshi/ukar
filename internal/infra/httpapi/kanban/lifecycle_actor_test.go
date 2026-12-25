package kbhttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type actorTestCardRepo struct {
	card   kanban.Card
	waived string
}

func (r *actorTestCardRepo) GetCard(context.Context, string) (kanban.Card, error) {
	return r.card, nil
}
func (r *actorTestCardRepo) ListCards(context.Context, kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{r.card}, nil
}
func (r *actorTestCardRepo) SaveCard(_ context.Context, c kanban.Card) error {
	r.card = c
	return nil
}
func (r *actorTestCardRepo) MoveCard(context.Context, string, kanban.CardStatus) error { return nil }
func (r *actorTestCardRepo) GenerateCardID(context.Context) (string, error)           { return "CD-NEW", nil }
func (r *actorTestCardRepo) SetGitState(context.Context, string, kanban.GitPhase, string) error {
	return nil
}
func (r *actorTestCardRepo) UpdateCriterion(context.Context, string, int, bool) error  { return nil }
func (r *actorTestCardRepo) AddCriterion(context.Context, string, string) error        { return nil }
func (r *actorTestCardRepo) AddLink(context.Context, string, string) error             { return nil }
func (r *actorTestCardRepo) RemoveLink(context.Context, string, string) error          { return nil }
func (r *actorTestCardRepo) DeleteCard(context.Context, string) error                  { return nil }
func (r *actorTestCardRepo) GetMetadata(_ context.Context, _, k string) (string, error) {
	return r.card.Metadata[k], nil
}
func (r *actorTestCardRepo) SetMetadata(_ context.Context, _, k, v string) error {
	if r.card.Metadata == nil {
		r.card.Metadata = map[string]string{}
	}
	r.card.Metadata[k] = v
	r.waived = v
	return nil
}

type actorTestGateRepo struct{}

func (actorTestGateRepo) SaveGate(context.Context, kanban.Gate) error { return nil }
func (actorTestGateRepo) ListGates(context.Context, string) ([]kanban.Gate, error) {
	return nil, nil
}
func (actorTestGateRepo) ListGatesByPhase(context.Context, string, string) ([]kanban.Gate, error) {
	return nil, nil
}

type actorTestClock struct{}

func (actorTestClock) Now() time.Time { return time.Time{} }

func TestVerifiedActorResolver_BlocksSpoofedBodyAndHeaders(t *testing.T) {
	cardRepo := &actorTestCardRepo{
		card: kanban.Card{ID: "CD-A1", WorkspaceID: "ukar", Agent: "author-bot", Status: kanban.StatusReview},
	}
	gov := kbapp.NewGovernanceService(cardRepo, actorTestGateRepo{}, actorTestClock{}, nil, nil, nil)
	cardSvc := kbapp.NewCardService(kbapp.CardPorts{
		Reader: cardRepo, Writer: cardRepo, Metadata: cardRepo,
	}, actorTestClock{}, "ukar")

	verified := ""
	h := NewKanbanHandlers(KanbanDeps{Card: cardSvc, Gov: gov, Cards: cardRepo, WorkspaceID: "ukar"}).
		WithActorResolver(func(*http.Request) string { return verified })
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	post := func(path, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("X-Ukar-Workspace", "ukar")
		req.Header.Set("X-Ukar-Agent", "fake-judge")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := post("/tools/kanban.gate-skip", `{"card_id":"CD-A1","phase":"review","name":"tests","evidence":"skip","actor":"fake-judge"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 on gate-skip with spoofed actor, got %d", code)
	}
	if code := post("/tools/kanban.card-waive-formal-drift", `{"card_id":"CD-A1","reason":"docs","actor":"fake-judge"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 on waive-formal-drift with spoofed actor, got %d", code)
	}

	// Self-waive by verified author must also return 403.
	verified = "author-bot"
	if code := post("/tools/kanban.gate-skip", `{"card_id":"CD-A1","phase":"review","name":"tests","evidence":"skip"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 on author self-skip, got %d", code)
	}
	if code := post("/tools/kanban.card-waive-formal-drift", `{"card_id":"CD-A1","reason":"docs"}`); code != http.StatusForbidden {
		t.Fatalf("expected 403 on author self-waive, got %d", code)
	}

	// Distinct verified actor succeeds on both endpoints.
	verified = "judge-bot"
	if code := post("/tools/kanban.gate-skip", `{"card_id":"CD-A1","phase":"review","name":"tests","evidence":"approved"}`); code != http.StatusOK {
		t.Fatalf("expected 200 on independent judge gate-skip, got %d", code)
	}
	if code := post("/tools/kanban.card-waive-formal-drift", `{"card_id":"CD-A1","reason":"docs-only"}`); code != http.StatusOK {
		t.Fatalf("expected 200 on independent judge waive-formal-drift, got %d", code)
	}
}
