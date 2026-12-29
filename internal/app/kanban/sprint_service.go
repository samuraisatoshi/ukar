package kbapp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// SprintSwapPorts bundles the card access ports needed by SprintService.Swap.
// All fields are optional; Swap returns an error if they are nil when called.
type SprintSwapPorts struct {
	CardReader kanban.CardReader
	CardWriter kanban.CardWriter
	CardMeta   kanban.CardMetadataWriter
}

// SprintService implements sprint lifecycle use cases. Velocity-actual at close
// is derived from the count of done cards assigned to the sprint.
type SprintService struct {
	repo      kanban.SprintRepo
	cards     kanban.CardQuerier
	clock     kanban.Clock
	swapPorts SprintSwapPorts
	onClose   func(context.Context, kanban.Sprint)
}

// NewSprintService wires a SprintService. An optional SprintSwapPorts enables
// the Swap use case; omit to keep backward-compatibility with tests.
func NewSprintService(repo kanban.SprintRepo, cards kanban.CardQuerier, clock kanban.Clock, opts ...SprintSwapPorts) *SprintService {
	svc := &SprintService{repo: repo, cards: cards, clock: clock}
	if len(opts) > 0 {
		svc.swapPorts = opts[0]
	}
	return svc
}

// WithOnClose attaches an optional post-save hook invoked when a sprint reaches closed.
func (s *SprintService) WithOnClose(fn func(context.Context, kanban.Sprint)) *SprintService {
	s.onClose = fn
	return s
}

// Create constructs and persists a planning sprint.
func (s *SprintService) Create(ctx context.Context, id, name, goal string, velocityPlanned int) (kanban.Sprint, error) {
	sp, err := kanban.NewSprint(id, name, goal, velocityPlanned, s.clock.Now())
	if err != nil {
		return kanban.Sprint{}, err
	}
	if err := s.repo.SaveSprint(ctx, sp); err != nil {
		return kanban.Sprint{}, err
	}
	return sp, nil
}

// DependsOn records that sprintID depends on dependsOn, rejecting
// self-dependencies (ErrSprintSelfDependency) and cycle-forming edges
// (ErrSprintDependencyCycle) before the link is persisted. Mirrors
// CardService.DependsOn (card_service.go) for the sprint aggregate.
func (s *SprintService) DependsOn(ctx context.Context, sprintID, dependsOn string) error {
	if sprintID == dependsOn {
		return kanban.ErrSprintSelfDependency
	}
	if _, err := s.repo.GetSprint(ctx, dependsOn); err != nil {
		return err
	}
	if err := s.checkNoCycle(ctx, sprintID, dependsOn); err != nil {
		return err
	}
	return s.repo.AddDependency(ctx, sprintID, dependsOn)
}

// RemoveDependency removes a previously recorded sprint dependency (no-op if absent).
func (s *SprintService) RemoveDependency(ctx context.Context, sprintID, dependsOn string) error {
	return s.repo.RemoveDependency(ctx, sprintID, dependsOn)
}

// AddInvariant appends a durable business/operational constraint to the
// sprint. Returns kanban.ErrEmptyInvariant for a blank string.
func (s *SprintService) AddInvariant(ctx context.Context, sprintID, invariant string) error {
	return s.repo.AddInvariant(ctx, sprintID, invariant)
}

// RemoveInvariant removes a previously recorded invariant (no-op if absent).
func (s *SprintService) RemoveInvariant(ctx context.Context, sprintID, invariant string) error {
	return s.repo.RemoveInvariant(ctx, sprintID, invariant)
}

// checkNoCycle returns ErrSprintDependencyCycle if making sprintID depend on
// target would introduce a cycle, i.e. target already (transitively) depends
// on sprintID. Mirrors CardService.checkNoCycle (card_service.go:389-404).
func (s *SprintService) checkNoCycle(ctx context.Context, sprintID, target string) error {
	seen := map[string]bool{}
	stack := []string{target}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == sprintID {
			return kanban.ErrSprintDependencyCycle
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		sp, err := s.repo.GetSprint(ctx, cur)
		if err != nil {
			if errors.Is(err, kanban.ErrNotFound) {
				continue
			}
			return err
		}
		stack = append(stack, sp.DependsOn...)
	}
	return nil
}

// Activate moves a planning sprint to active and records the start time.
// Returns kanban.ErrInvalidTransition when the sprint is not in planning.
// Returns kanban.ErrSprintGoalRequired when the sprint has no goal.
func (s *SprintService) Activate(ctx context.Context, id string) error {
	sp, err := s.repo.GetSprint(ctx, id)
	if err != nil {
		return err
	}
	if !sp.CanActivate() {
		return kanban.ErrInvalidTransition
	}
	if err := sp.Validate(); err != nil {
		return err
	}
	sp.Status = kanban.SprintActive
	sp.StartedAt = s.clock.Now()
	return s.repo.SaveSprint(ctx, sp)
}

// Get returns the sprint by ID. Returns kanban.ErrNotFound when absent.
func (s *SprintService) Get(ctx context.Context, id string) (kanban.Sprint, error) {
	return s.repo.GetSprint(ctx, id)
}

// Cancel marks a planning or active sprint as cancelled. Returns
// kanban.ErrInvalidTransition when the sprint is already closed or cancelled.
func (s *SprintService) Cancel(ctx context.Context, id string) error {
	sp, err := s.repo.GetSprint(ctx, id)
	if err != nil {
		return err
	}
	if !sp.CanCancel() {
		return kanban.ErrInvalidTransition
	}
	sp.Status = kanban.SprintCancelled
	return s.repo.SaveSprint(ctx, sp)
}

// Backlog returns all cards assigned to the sprint regardless of status.
func (s *SprintService) Backlog(ctx context.Context, sprintID string) ([]kanban.Card, error) {
	// Verify the sprint exists before querying its cards.
	if _, err := s.repo.GetSprint(ctx, sprintID); err != nil {
		return nil, err
	}
	return s.cards.BySprint(ctx, sprintID)
}

// Close moves an active sprint to closed, recording the close time and the
// actual velocity (number of done cards in the sprint). Returns
// kanban.ErrInvalidTransition when the sprint is not active.
func (s *SprintService) Close(ctx context.Context, id string) error {
	sp, err := s.repo.GetSprint(ctx, id)
	if err != nil {
		return err
	}
	if !sp.CanClose() {
		return kanban.ErrInvalidTransition
	}
	cards, err := s.cards.BySprint(ctx, id)
	if err != nil {
		return err
	}
	done := 0
	for _, c := range cards {
		if c.Status == kanban.StatusDone {
			done++
		}
	}
	sp.Status = kanban.SprintClosed
	sp.ClosedAt = s.clock.Now()
	sp.VelocityActual = done
	if err := s.repo.SaveSprint(ctx, sp); err != nil {
		return err
	}
	if s.onClose != nil {
		s.onClose(ctx, sp)
	}
	return nil
}

// SyncOnCardDoing activates the card's sprint when it is still in planning, so the
// sprint lifecycle does not depend on a manual sprint-activate (CD-728). No-op when
// sprintID is empty or the sprint is not activatable (already active/closed/cancelled).
// Idempotent. Returns the sprint's Validate error (e.g. goal required) so callers can
// treat it best-effort.
func (s *SprintService) SyncOnCardDoing(ctx context.Context, sprintID string) error {
	if sprintID == "" {
		return nil
	}
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return err
	}
	if !sp.CanActivate() {
		return nil // already active/closed/cancelled — no-op
	}
	if err := sp.Validate(); err != nil {
		return err
	}
	sp.Status = kanban.SprintActive
	sp.StartedAt = s.clock.Now()
	return s.repo.SaveSprint(ctx, sp)
}

// SyncOnCardDone records progress on the card's sprint after a card reaches done:
// velocity_actual is set to the done-card count, and the sprint auto-closes when every
// assigned card is done (CD-728). No-op when sprintID is empty or the sprint is not
// active. Idempotent — re-running yields the same velocity and closed state.
func (s *SprintService) SyncOnCardDone(ctx context.Context, sprintID string) error {
	if sprintID == "" {
		return nil
	}
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return err
	}
	if sp.Status != kanban.SprintActive {
		return nil // only active sprints track velocity / auto-close
	}
	cards, err := s.cards.BySprint(ctx, sprintID)
	if err != nil {
		return err
	}
	done := 0
	for _, c := range cards {
		if c.Status == kanban.StatusDone {
			done++
		}
	}
	sp.VelocityActual = done
	autoClosed := false
	if len(cards) > 0 && done == len(cards) {
		sp.Status = kanban.SprintClosed
		sp.ClosedAt = s.clock.Now()
		autoClosed = true
	}
	if err := s.repo.SaveSprint(ctx, sp); err != nil {
		return err
	}
	if autoClosed && s.onClose != nil {
		s.onClose(ctx, sp)
	}
	return nil
}

// Update applies a patch to mutable sprint fields. Only non-nil arguments are
// applied; absent fields are left unchanged. Returns ErrInvalidTransition when
// the sprint is closed or cancelled (AC: closed rejects with 422).
func (s *SprintService) Update(ctx context.Context, id string, name, goal *string, velocityPlanned *int) error {
	sp, err := s.repo.GetSprint(ctx, id)
	if err != nil {
		return err
	}
	if sp.Status == kanban.SprintClosed || sp.Status == kanban.SprintCancelled {
		return kanban.ErrInvalidTransition
	}
	if name != nil {
		if *name == "" {
			return kanban.ErrEmptyName
		}
		sp.Name = *name
	}
	if goal != nil {
		sp.Goal = *goal
	}
	if velocityPlanned != nil {
		if *velocityPlanned < 0 {
			return kanban.ErrInvalidVelocity
		}
		sp.VelocityPlanned = *velocityPlanned
	}
	return s.repo.SaveSprint(ctx, sp)
}

// Swap atomically exchanges cards within an active sprint's scope. removeCardID
// must be in the sprint and in ready/backlog status (not doing or review).
// addCardID is assigned to the sprint, bypassing the freeze guard. A swap note
// is written to the removed card's metadata (key "swap_note"). Returns
// ErrInvalidTransition when the sprint is not active or the removed card is
// already in doing/review.
func (s *SprintService) Swap(ctx context.Context, sprintID, removeCardID, addCardID, reason string) error {
	if s.swapPorts.CardReader == nil || s.swapPorts.CardWriter == nil {
		return fmt.Errorf("kanban: sprint swap ports not configured")
	}
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return err
	}
	if sp.Status != kanban.SprintActive {
		return kanban.ErrInvalidTransition
	}
	removeCard, err := s.swapPorts.CardReader.GetCard(ctx, removeCardID)
	if err != nil {
		return fmt.Errorf("swap: remove card: %w", err)
	}
	if removeCard.SprintID != sprintID {
		return kanban.ErrCardNotInSprint
	}

	if removeCard.Status == kanban.StatusDoing || removeCard.Status == kanban.StatusReview {
		return kanban.ErrInvalidTransition
	}
	removeCard.SprintID = ""
	if err := s.swapPorts.CardWriter.SaveCard(ctx, removeCard); err != nil {
		return fmt.Errorf("swap: unassign removed card: %w", err)
	}
	if s.swapPorts.CardMeta != nil {
		note := fmt.Sprintf(`{"swapped_from":%q,"reason":%q,"date":%q}`, sprintID, reason, s.clock.Now().Format(time.RFC3339))
		_ = s.swapPorts.CardMeta.SetMetadata(ctx, removeCardID, "swap_note", note)
	}
	addCard, err := s.swapPorts.CardReader.GetCard(ctx, addCardID)
	if err != nil {
		return fmt.Errorf("swap: add card: %w", err)
	}
	addCard.SprintID = sprintID
	// CD-SPRINT-VALUE-BINDING: Swap is the only path that injects a card into
	// an already-active sprint (checkSprintFreeze blocks AssignSprint there) —
	// stamp Origin=emergent so it's traceable as unplanned work.
	addCard.Origin = kanban.OriginEmergent
	return s.swapPorts.CardWriter.SaveCard(ctx, addCard)
}

// ForkResult reports how a sprint fork classified and migrated its cards.
type ForkResult struct {
	SprintID    string   `json:"sprint_id"`    // unchanged, still active
	CloneID     string   `json:"clone_id"`     // planning, holds the not-started cards
	EmergencyID string   `json:"emergency_id"` // planning, no dependency, jumps the queue
	InFlight    []string `json:"in_flight"`    // card IDs left untouched in sprintID
	Migrated    []string `json:"migrated"`     // card IDs moved to CloneID
}

// forkClass classifies a card status for SprintService.Fork.
type forkClass int

const (
	// forkInFlight: execution work already invested — doing, review, tested
	// (finished but not yet closed out), or blocked (gated mid-flight, not
	// un-started). Stays in the forked sprint untouched.
	forkInFlight forkClass = iota
	// forkNotStarted: no execution investment — backlog, grooming, ready.
	// Migrates to the clone sprint.
	forkNotStarted
	// forkTerminal: done or discarded. Never touched by Fork either way.
	forkTerminal
)

func classifyForFork(status kanban.CardStatus) forkClass {
	switch status {
	case kanban.StatusDoing, kanban.StatusReview, kanban.StatusTested, kanban.StatusBlocked:
		return forkInFlight
	case kanban.StatusBacklog, kanban.StatusGrooming, kanban.StatusReady:
		return forkNotStarted
	default: // done, discarded
		return forkTerminal
	}
}

// Fork splits an active sprint in two without closing it, protecting
// in-flight work from a priority interruption (CD-SPRINT-FORK). Cards with
// execution already invested (doing/review/tested/blocked) stay in sprintID,
// which remains active and untouched. Not-yet-started cards (backlog/
// grooming/ready) migrate to a new clone sprint (cloneID, planning, goal
// cloneGoal). A separate emergency sprint (emergencyID, planning, goal
// emergencyGoal, no dependencies) is created to jump the queue, and the
// clone is made to depend on it (Sprint.DependsOn) so the protected planned
// value resumes only after the emergency is closed.
func (s *SprintService) Fork(ctx context.Context, sprintID, cloneID, cloneGoal, emergencyID, emergencyGoal string) (ForkResult, error) {
	if s.swapPorts.CardWriter == nil {
		return ForkResult{}, fmt.Errorf("kanban: sprint fork ports not configured")
	}
	if cloneGoal == "" || emergencyGoal == "" {
		return ForkResult{}, kanban.ErrSprintGoalRequired
	}
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return ForkResult{}, err
	}
	if sp.Status != kanban.SprintActive {
		return ForkResult{}, kanban.ErrInvalidTransition
	}
	for _, id := range []string{cloneID, emergencyID} {
		if _, err := s.repo.GetSprint(ctx, id); err == nil {
			return ForkResult{}, kanban.ErrSprintAlreadyExists
		} else if !errors.Is(err, kanban.ErrNotFound) {
			return ForkResult{}, err
		}
	}

	cards, err := s.cards.BySprint(ctx, sprintID)
	if err != nil {
		return ForkResult{}, err
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].ID < cards[j].ID })

	clone, err := kanban.NewSprint(cloneID, cloneID, cloneGoal, 0, s.clock.Now())
	if err != nil {
		return ForkResult{}, err
	}
	if err := s.repo.SaveSprint(ctx, clone); err != nil {
		return ForkResult{}, err
	}
	emergency, err := kanban.NewSprint(emergencyID, emergencyID, emergencyGoal, 0, s.clock.Now())
	if err != nil {
		return ForkResult{}, err
	}
	if err := s.repo.SaveSprint(ctx, emergency); err != nil {
		return ForkResult{}, err
	}

	result := ForkResult{SprintID: sprintID, CloneID: cloneID, EmergencyID: emergencyID}
	for _, c := range cards {
		switch classifyForFork(c.Status) {
		case forkInFlight:
			result.InFlight = append(result.InFlight, c.ID)
		case forkNotStarted:
			c.SprintID = cloneID
			if err := s.swapPorts.CardWriter.SaveCard(ctx, c); err != nil {
				return ForkResult{}, fmt.Errorf("fork: migrate card %q to clone: %w", c.ID, err)
			}
			result.Migrated = append(result.Migrated, c.ID)
		case forkTerminal:
			// done/discarded — leave untouched, don't count as migrated.
		}
	}

	if err := s.DependsOn(ctx, cloneID, emergencyID); err != nil {
		return ForkResult{}, fmt.Errorf("fork: clone depends_on emergency: %w", err)
	}
	return result, nil
}

// ReplanResult is the output of a sprint replan operation.
type ReplanResult struct {
	ClosedSprintID string   `json:"closed_sprint_id"`
	CarryForward   []string `json:"carry_forward"` // card IDs not in done status
}

// Replan partially closes an active sprint for replanning. The sprint is closed
// with its current velocity (done card count). Returns carry_forward card IDs
// (non-done) to assign to the next sprint. Returns ErrInvalidTransition when
// the sprint is not active.
func (s *SprintService) Replan(ctx context.Context, sprintID string) (ReplanResult, error) {
	sp, err := s.repo.GetSprint(ctx, sprintID)
	if err != nil {
		return ReplanResult{}, err
	}
	if sp.Status != kanban.SprintActive {
		return ReplanResult{}, kanban.ErrInvalidTransition
	}
	cards, err := s.cards.BySprint(ctx, sprintID)
	if err != nil {
		return ReplanResult{}, err
	}
	done := 0
	var carryForward []string
	for _, c := range cards {
		if c.Status == kanban.StatusDone {
			done++
		} else {
			carryForward = append(carryForward, c.ID)
		}
	}
	sp.Status = kanban.SprintClosed
	sp.ClosedAt = s.clock.Now()
	sp.VelocityActual = done
	if err := s.repo.SaveSprint(ctx, sp); err != nil {
		return ReplanResult{}, err
	}
	return ReplanResult{ClosedSprintID: sprintID, CarryForward: carryForward}, nil
}
