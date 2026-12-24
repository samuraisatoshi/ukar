// CD-AGENT-PROFILE-HIERARCHY-T02: ProfileService.Resolve merge coverage.
package agentcontext

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeCards struct{ cards map[string]kanban.Card }

func (f *fakeCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}
func (f *fakeCards) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

type fakeProfileRepo struct {
	epics map[string]domain.EpicAgentProfile
	cards map[string]domain.CardAgentProfile
}

func newFakeProfileRepo() *fakeProfileRepo {
	return &fakeProfileRepo{epics: map[string]domain.EpicAgentProfile{}, cards: map[string]domain.CardAgentProfile{}}
}
func (f *fakeProfileRepo) GetEpicProfile(_ context.Context, id string) (domain.EpicAgentProfile, error) {
	p, ok := f.epics[id]
	if !ok {
		return domain.EpicAgentProfile{}, domain.ErrNotFound
	}
	return p, nil
}
func (f *fakeProfileRepo) UpsertEpicProfile(_ context.Context, p domain.EpicAgentProfile) error {
	f.epics[p.EpicID] = p
	return nil
}
func (f *fakeProfileRepo) GetCardProfile(_ context.Context, id string) (domain.CardAgentProfile, error) {
	p, ok := f.cards[id]
	if !ok {
		return domain.CardAgentProfile{}, domain.ErrNotFound
	}
	return p, nil
}
func (f *fakeProfileRepo) UpsertCardProfile(_ context.Context, p domain.CardAgentProfile) error {
	f.cards[p.CardID] = p
	return nil
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestResolve_OnlyEpicProfile(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newFakeProfileRepo()
	repo.epics["EP-1"] = domain.EpicAgentProfile{EpicID: "EP-1", Skills: []string{"go"}, Donts: []string{"no hardcoded enums"}}
	svc := NewProfileService(repo, cards, fixedClock{t: time.Now()})

	got, err := svc.Resolve(context.Background(), "CD-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(got.Skills) != 1 || got.Skills[0] != "go" {
		t.Errorf("Skills = %v, want [go]", got.Skills)
	}
	if len(got.Donts) != 1 || got.Donts[0] != "no hardcoded enums" {
		t.Errorf("Donts = %v, want [no hardcoded enums]", got.Donts)
	}
}

func TestResolve_OnlyCardProfile(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1"}}} // no epic
	repo := newFakeProfileRepo()
	repo.cards["CD-1"] = domain.CardAgentProfile{CardID: "CD-1", Learnings: []string{"pricing engine is currency-sensitive"}}
	svc := NewProfileService(repo, cards, fixedClock{t: time.Now()})

	got, err := svc.Resolve(context.Background(), "CD-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.EpicID != "" {
		t.Errorf("EpicID = %q, want empty", got.EpicID)
	}
	if len(got.Learnings) != 1 || got.Learnings[0] != "pricing engine is currency-sensitive" {
		t.Errorf("Learnings = %v, want [pricing engine is currency-sensitive]", got.Learnings)
	}
}

func TestResolve_BothProfiles_CardAppendedAfterEpic(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newFakeProfileRepo()
	repo.epics["EP-1"] = domain.EpicAgentProfile{EpicID: "EP-1", Donts: []string{"generalize across CPG segments"}}
	repo.cards["CD-1"] = domain.CardAgentProfile{CardID: "CD-1", Donts: []string{"this card specifically touches beverage pricing"}}
	svc := NewProfileService(repo, cards, fixedClock{t: time.Now()})

	got, err := svc.Resolve(context.Background(), "CD-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := []string{"generalize across CPG segments", "this card specifically touches beverage pricing"}
	if len(got.Donts) != 2 || got.Donts[0] != want[0] || got.Donts[1] != want[1] {
		t.Fatalf("Donts = %v, want %v (epic first, card appended after)", got.Donts, want)
	}
}

func TestResolve_NeitherProfile_EmptyNotError(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newFakeProfileRepo() // no profiles set at all
	svc := NewProfileService(repo, cards, fixedClock{t: time.Now()})

	got, err := svc.Resolve(context.Background(), "CD-1")
	if err != nil {
		t.Fatalf("Resolve must not error when no profiles exist, got: %v", err)
	}
	if len(got.Skills) != 0 || len(got.Learnings) != 0 || len(got.Dos) != 0 || len(got.Donts) != 0 {
		t.Fatalf("want all-empty ResolvedProfile, got %+v", got)
	}
}

func TestResolve_CardNotFound_Errors(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{}}
	repo := newFakeProfileRepo()
	svc := NewProfileService(repo, cards, fixedClock{t: time.Now()})

	if _, err := svc.Resolve(context.Background(), "CD-MISSING"); !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("want kanban.ErrNotFound for a nonexistent card, got %v", err)
	}
}
