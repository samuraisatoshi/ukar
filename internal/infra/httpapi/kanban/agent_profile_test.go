// CD-AGENT-PROFILE-HIERARCHY-T03: HTTP-level coverage for
// kanban.agent-profile-epic-set/card-set/resolve.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type apFakeCards struct{ cards map[string]kanban.Card }

func (f *apFakeCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}
func (f *apFakeCards) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

type apFakeRepo struct {
	epics map[string]domain.EpicAgentProfile
	cards map[string]domain.CardAgentProfile
}

func newAPFakeRepo() *apFakeRepo {
	return &apFakeRepo{epics: map[string]domain.EpicAgentProfile{}, cards: map[string]domain.CardAgentProfile{}}
}
func (f *apFakeRepo) GetEpicProfile(_ context.Context, id string) (domain.EpicAgentProfile, error) {
	p, ok := f.epics[id]
	if !ok {
		return domain.EpicAgentProfile{}, domain.ErrNotFound
	}
	return p, nil
}
func (f *apFakeRepo) UpsertEpicProfile(_ context.Context, p domain.EpicAgentProfile) error {
	f.epics[p.EpicID] = p
	return nil
}
func (f *apFakeRepo) GetCardProfile(_ context.Context, id string) (domain.CardAgentProfile, error) {
	p, ok := f.cards[id]
	if !ok {
		return domain.CardAgentProfile{}, domain.ErrNotFound
	}
	return p, nil
}
func (f *apFakeRepo) UpsertCardProfile(_ context.Context, p domain.CardAgentProfile) error {
	f.cards[p.CardID] = p
	return nil
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func newAgentProfileTestServer(t *testing.T) (*httptest.Server, *apFakeRepo) {
	t.Helper()
	cards := &apFakeCards{cards: map[string]kanban.Card{
		"CD-1": {ID: "CD-1", EpicID: "EP-1"},
	}}
	repo := newAPFakeRepo()
	svc := acapp.NewProfileService(repo, cards, realClock{})
	h := NewAgentProfileHandlers(func(string) *acapp.ProfileService { return svc }, "WS-BOOT")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), repo
}

func TestAgentProfileEpicSet_HappyPath(t *testing.T) {
	srv, repo := newAgentProfileTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-profile-epic-set", "application/json",
		bytes.NewBufferString(`{"epic_id":"EP-1","donts":["no hardcoded industry enum"]}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if p := repo.epics["EP-1"]; len(p.Donts) != 1 || p.Donts[0] != "no hardcoded industry enum" {
		t.Fatalf("epic profile not persisted: %+v", p)
	}
}

func TestAgentProfileEpicSet_MissingEpicID(t *testing.T) {
	srv, _ := newAgentProfileTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-profile-epic-set", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestAgentProfileCardSet_HappyPath(t *testing.T) {
	srv, repo := newAgentProfileTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-profile-card-set", "application/json",
		bytes.NewBufferString(`{"card_id":"CD-1","skills":["go"]}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	if p := repo.cards["CD-1"]; len(p.Skills) != 1 || p.Skills[0] != "go" {
		t.Fatalf("card profile not persisted: %+v", p)
	}
}

func TestAgentProfileResolve_MergesEpicAndCard(t *testing.T) {
	srv, _ := newAgentProfileTestServer(t)
	defer srv.Close()

	post := func(path, body string) {
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("post %s: %v", path, err)
		}
		resp.Body.Close()
	}
	post("/tools/kanban.agent-profile-epic-set", `{"epic_id":"EP-1","donts":["generalize across CPG segments"]}`)
	post("/tools/kanban.agent-profile-card-set", `{"card_id":"CD-1","donts":["this card touches beverage pricing"]}`)

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-profile-resolve", "application/json",
		bytes.NewBufferString(`{"card_id":"CD-1"}`))
	if err != nil {
		t.Fatalf("post resolve: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got domain.ResolvedProfile
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Donts) != 2 || got.Donts[0] != "generalize across CPG segments" || got.Donts[1] != "this card touches beverage pricing" {
		t.Fatalf("Donts = %v, want epic-then-card merge", got.Donts)
	}
}

func TestAgentProfileResolve_CardNotFound_Returns404(t *testing.T) {
	srv, _ := newAgentProfileTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.agent-profile-resolve", "application/json",
		bytes.NewBufferString(`{"card_id":"CD-MISSING"}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404, got %d", resp.StatusCode)
	}
}
