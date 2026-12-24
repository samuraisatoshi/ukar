// Package agentcontext orchestrates EpicAgentProfile/CardAgentProfile
// (EP-AGENT-PROFILE-HIERARCHY): use cases for upserting and resolving the
// merged working-context view for a card.
package agentcontext

import (
	"context"
	"errors"
	"fmt"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Clock supplies wall-clock time; injected so tests use a fixed clock.
type Clock interface {
	Now() time.Time
}

// ProfileService implements the EP-AGENT-PROFILE-HIERARCHY use cases.
type ProfileService struct {
	repo  domain.ProfileRepository
	cards kanban.CardReader
	clock Clock
}

// NewProfileService wires a ProfileService. cards resolves a card's current
// EpicID live on every Resolve call — never cached in a profile record.
func NewProfileService(repo domain.ProfileRepository, cards kanban.CardReader, clock Clock) *ProfileService {
	return &ProfileService{repo: repo, cards: cards, clock: clock}
}

// UpsertEpicProfile creates or overwrites the epic's working-context profile.
func (s *ProfileService) UpsertEpicProfile(ctx context.Context, epicID string, skills, learnings, dos, donts []string) error {
	return s.repo.UpsertEpicProfile(ctx, domain.EpicAgentProfile{
		EpicID: epicID, Skills: skills, Learnings: learnings, Dos: dos, Donts: donts,
		UpdatedAt: s.clock.Now(),
	})
}

// UpsertCardProfile creates or overwrites the card's working-context profile.
func (s *ProfileService) UpsertCardProfile(ctx context.Context, cardID string, skills, learnings, dos, donts []string) error {
	return s.repo.UpsertCardProfile(ctx, domain.CardAgentProfile{
		CardID: cardID, Skills: skills, Learnings: learnings, Dos: dos, Donts: donts,
		UpdatedAt: s.clock.Now(),
	})
}

// GetEpicProfile returns the epic's profile, or an all-empty
// EpicAgentProfile (never an error) when none has been set — mirrors
// Resolve's "no profile = empty section, not an error" convention.
func (s *ProfileService) GetEpicProfile(ctx context.Context, epicID string) (domain.EpicAgentProfile, error) {
	p, err := s.repo.GetEpicProfile(ctx, epicID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.EpicAgentProfile{EpicID: epicID}, nil
		}
		return domain.EpicAgentProfile{}, fmt.Errorf("agentcontext: get epic profile %q: %w", epicID, err)
	}
	return p, nil
}

// Resolve returns the merged working context for cardID: the card's current
// EpicID is looked up live (never cached), then the epic profile (if any)
// and the card profile (if any) are merged — each field is the epic's items
// followed by the card's items. A card with no epic, or with neither profile
// set, resolves to an all-empty ResolvedProfile — never an error.
func (s *ProfileService) Resolve(ctx context.Context, cardID string) (domain.ResolvedProfile, error) {
	result := domain.ResolvedProfile{CardID: cardID}

	card, err := s.cards.GetCard(ctx, cardID)
	if err != nil {
		return domain.ResolvedProfile{}, fmt.Errorf("agentcontext: resolve card %q: %w", cardID, err)
	}
	result.EpicID = card.EpicID

	if result.EpicID != "" {
		epicProfile, err := s.repo.GetEpicProfile(ctx, result.EpicID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return domain.ResolvedProfile{}, fmt.Errorf("agentcontext: get epic profile %q: %w", result.EpicID, err)
		}
		if err == nil {
			result.Skills = append(result.Skills, epicProfile.Skills...)
			result.Learnings = append(result.Learnings, epicProfile.Learnings...)
			result.Dos = append(result.Dos, epicProfile.Dos...)
			result.Donts = append(result.Donts, epicProfile.Donts...)
		}
	}

	cardProfile, err := s.repo.GetCardProfile(ctx, cardID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.ResolvedProfile{}, fmt.Errorf("agentcontext: get card profile %q: %w", cardID, err)
	}
	if err == nil {
		result.Skills = append(result.Skills, cardProfile.Skills...)
		result.Learnings = append(result.Learnings, cardProfile.Learnings...)
		result.Dos = append(result.Dos, cardProfile.Dos...)
		result.Donts = append(result.Donts, cardProfile.Donts...)
	}

	return result, nil
}
