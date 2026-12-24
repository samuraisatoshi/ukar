package agentcontext_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
)

// fakeRepo is an in-memory agentcontext.ProfileRepository for domain-level
// upsert-idempotency coverage (CD-AGENT-PROFILE-HIERARCHY-T01).
type fakeRepo struct {
	epics map[string]agentcontext.EpicAgentProfile
	cards map[string]agentcontext.CardAgentProfile
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{epics: map[string]agentcontext.EpicAgentProfile{}, cards: map[string]agentcontext.CardAgentProfile{}}
}

func (f *fakeRepo) GetEpicProfile(_ context.Context, epicID string) (agentcontext.EpicAgentProfile, error) {
	p, ok := f.epics[epicID]
	if !ok {
		return agentcontext.EpicAgentProfile{}, agentcontext.ErrNotFound
	}
	return p, nil
}
func (f *fakeRepo) UpsertEpicProfile(_ context.Context, p agentcontext.EpicAgentProfile) error {
	f.epics[p.EpicID] = p
	return nil
}
func (f *fakeRepo) GetCardProfile(_ context.Context, cardID string) (agentcontext.CardAgentProfile, error) {
	p, ok := f.cards[cardID]
	if !ok {
		return agentcontext.CardAgentProfile{}, agentcontext.ErrNotFound
	}
	return p, nil
}
func (f *fakeRepo) UpsertCardProfile(_ context.Context, p agentcontext.CardAgentProfile) error {
	f.cards[p.CardID] = p
	return nil
}

func TestUpsertEpicProfile_Idempotent(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()
	p := agentcontext.EpicAgentProfile{EpicID: "EP-1", Skills: []string{"go"}, UpdatedAt: time.Now()}

	if err := repo.UpsertEpicProfile(ctx, p); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	p.Skills = []string{"go", "postgres"}
	if err := repo.UpsertEpicProfile(ctx, p); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	got, err := repo.GetEpicProfile(ctx, "EP-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(got.Skills) != 2 {
		t.Fatalf("Skills = %v, want overwritten to [go postgres]", got.Skills)
	}
}

func TestUpsertCardProfile_Idempotent(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()
	p := agentcontext.CardAgentProfile{CardID: "CD-1", Donts: []string{"don't hardcode"}, UpdatedAt: time.Now()}

	if err := repo.UpsertCardProfile(ctx, p); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if err := repo.UpsertCardProfile(ctx, p); err != nil {
		t.Fatalf("second upsert (idempotent): %v", err)
	}
	got, err := repo.GetCardProfile(ctx, "CD-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(got.Donts) != 1 || got.Donts[0] != "don't hardcode" {
		t.Fatalf("Donts = %v, want [don't hardcode]", got.Donts)
	}
}

func TestGetEpicProfile_NotFound(t *testing.T) {
	repo := newFakeRepo()
	if _, err := repo.GetEpicProfile(context.Background(), "EP-MISSING"); !errors.Is(err, agentcontext.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestGetCardProfile_NotFound(t *testing.T) {
	repo := newFakeRepo()
	if _, err := repo.GetCardProfile(context.Background(), "CD-MISSING"); !errors.Is(err, agentcontext.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
