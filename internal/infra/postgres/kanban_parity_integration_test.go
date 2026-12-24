//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// kbClock is a fixed kanban.Clock for deterministic timestamps.
type kbClock struct{}

func (kbClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

// kbStack wires the real PG repos + services against a fresh container — the
// same composition the production binary uses, minus the HTTP layer.
type kbStack struct {
	card   *kbapp.CardService
	sprint *kbapp.SprintService
	epic   *kbapp.EpicService
	gov    *kbapp.GovernanceService
	cards  *postgres.PgCardRepo
	ws     string
}

func newKbStack(t *testing.T) kbStack {
	t.Helper()
	pool := kbBoot(t)
	ws := "ws-parity"
	cardRepo := postgres.NewPgCardRepo(pool, ws)
	sprintRepo := postgres.NewPgSprintRepo(pool, ws)
	epicRepo := postgres.NewPgEpicRepo(pool, ws)
	gateRepo := postgres.NewPgGateRepo(pool, ws)
	boardRepo := postgres.NewPgBoardRepo(pool, ws)
	ctx := context.Background()
	// Seed a board with a doing WIP limit of 2.
	if _, err := pool.Exec(ctx,
		`INSERT INTO kb_columns (workspace_id, status, title, wip_limit, position)
		 VALUES ($1,'doing','Doing',2,3)`, ws); err != nil {
		t.Fatalf("seed columns: %v", err)
	}
	clock := kbClock{}
	return kbStack{
		card: kbapp.NewCardService(kbapp.CardPorts{
			Reader: cardRepo, Writer: cardRepo, Criteria: cardRepo, Links: cardRepo, Board: boardRepo,
			// Gates must be wired for checkDoneGate to evaluate real state
			// instead of nil-panicking (fixed in card_service.go) or being
			// silently skipped — a card with no registered gates still needs
			// ListGates to return an empty, non-blocking slice.
			Gates: gateRepo,
		}, clock, ws),
		sprint: kbapp.NewSprintService(sprintRepo, cardRepo, clock),
		epic:   kbapp.NewEpicService(epicRepo, clock),
		// CD-737: realign with current NewGovernanceService signature (policyReader,
		// sprintRepo, cardTaskRepo were added later). This parity test only exercises
		// gate ops (RunGate/PassGate/FailGate/PhaseGatesMet) which need neither the
		// policy reader nor the cardtask repo, so nil is safe here.
		gov:   kbapp.NewGovernanceService(cardRepo, gateRepo, clock, nil, sprintRepo, nil),
		cards: cardRepo,
		ws:    ws,
	}
}

// readyCard persists a fully-groomed, sprint+agent-assigned card in 'ready'.
func (s kbStack) readyCard(t *testing.T, id, sprintID string) {
	t.Helper()
	c, _ := kanban.NewCard(id, s.ws, "t "+id, "[[d]]", kanban.PriorityHigh, kbClock{}.Now(),
		[]kanban.Criterion{{Description: "a"}, {Description: "b"}})
	c.ScopeDoc = "x.md"
	c.SprintID = sprintID
	c.Agent = "dev"
	c.Status = kanban.StatusReady
	if err := s.cards.SaveCard(context.Background(), c); err != nil {
		t.Fatalf("seed ready card %s: %v", id, err)
	}
}

// Scenario: full FSM lifecycle ready->doing->review->tested->done.
func TestParityFSMLifecycle(t *testing.T) {
	s := newKbStack(t)
	ctx := context.Background()
	if _, err := s.sprint.Create(ctx, "SP-1", "S", "g", 5); err != nil {
		t.Fatalf("sprint create: %v", err)
	}
	if err := s.sprint.Activate(ctx, "SP-1"); err != nil {
		t.Fatalf("sprint activate: %v", err)
	}
	s.readyCard(t, "CD-1", "SP-1")

	for _, to := range []kanban.CardStatus{
		kanban.StatusDoing, kanban.StatusReview, kanban.StatusTested, kanban.StatusDone,
	} {
		// kanban.ErrNoACsMet: a card cannot reach review without at least one
		// acceptance criterion marked as met — mark one right before the
		// doing->review transition, matching the real governance rule.
		if to == kanban.StatusReview {
			if err := s.card.MeetCriterion(ctx, "CD-1", 0); err != nil {
				t.Fatalf("meet criterion CD-1[0]: %v", err)
			}
		}
		// A stricter rule blocks done: ALL acceptance criteria must be met
		// (not just one) — meet the remaining one before doing->...->done.
		if to == kanban.StatusTested {
			if err := s.card.MeetCriterion(ctx, "CD-1", 1); err != nil {
				t.Fatalf("meet criterion CD-1[1]: %v", err)
			}
		}
		if err := s.card.Move(ctx, "CD-1", to); err != nil {
			t.Fatalf("move CD-1 -> %s: %v", to, err)
		}
	}
	got, _ := s.cards.GetCard(ctx, "CD-1")
	if got.Status != kanban.StatusDone || got.StartedAt.IsZero() {
		t.Errorf("lifecycle end state wrong: %+v", got)
	}

	// Invalid transition is rejected.
	s.readyCard(t, "CD-X", "SP-1")
	if err := s.card.Move(ctx, "CD-X", kanban.StatusDone); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Errorf("ready->done: want ErrInvalidTransition, got %v", err)
	}
}

// Scenario: WIP limit enforcement at the doing column.
func TestParityWIPEnforcement(t *testing.T) {
	s := newKbStack(t)
	ctx := context.Background()
	_, _ = s.sprint.Create(ctx, "SP-1", "S", "g", 5)
	_ = s.sprint.Activate(ctx, "SP-1")

	// Two cards already in doing (limit 2).
	for _, id := range []string{"CD-A", "CD-B"} {
		s.readyCard(t, id, "SP-1")
		if err := s.card.Move(ctx, id, kanban.StatusDoing); err != nil {
			t.Fatalf("move %s -> doing: %v", id, err)
		}
	}
	// Third card cannot enter doing.
	s.readyCard(t, "CD-C", "SP-1")
	if err := s.card.Move(ctx, "CD-C", kanban.StatusDoing); !errors.Is(err, kanban.ErrWipExceeded) {
		t.Errorf("3rd doing: want ErrWipExceeded, got %v", err)
	}
}

// Scenario: doing pre-conditions (groomed + sprint + agent).
func TestParityDoingPreconditions(t *testing.T) {
	s := newKbStack(t)
	ctx := context.Background()
	// Ungroomed ready card (no scope/criteria/sprint/agent).
	c, _ := kanban.NewCard("CD-NG", s.ws, "t", "[[d]]", kanban.PriorityHigh, kbClock{}.Now(), nil)
	c.Status = kanban.StatusReady
	_ = s.cards.SaveCard(ctx, c)
	if err := s.card.Move(ctx, "CD-NG", kanban.StatusDoing); !errors.Is(err, kanban.ErrNotGroomed) {
		t.Errorf("want ErrNotGroomed, got %v", err)
	}
}

// Scenario: gates block phase advancement until resolved.
func TestParityGates(t *testing.T) {
	s := newKbStack(t)
	ctx := context.Background()
	s.readyCard(t, "CD-G", "")

	if err := s.gov.RunGate(ctx, "CD-G", "review", "build"); err != nil {
		t.Fatalf("run gate: %v", err)
	}
	if ok, _ := s.gov.PhaseGatesMet(ctx, "CD-G", "review"); ok {
		t.Error("pending gate must block")
	}
	if err := s.gov.FailGate(ctx, "CD-G", "review", "build", "compile error"); err != nil {
		t.Fatalf("fail gate: %v", err)
	}
	if ok, _ := s.gov.PhaseGatesMet(ctx, "CD-G", "review"); ok {
		t.Error("failed gate must block")
	}
	if err := s.gov.PassGate(ctx, "CD-G", "review", "build", "go build + vet pass"); err != nil {
		t.Fatalf("pass gate: %v", err)
	}
	if ok, _ := s.gov.PhaseGatesMet(ctx, "CD-G", "review"); !ok {
		t.Error("passed gate must unblock")
	}
}

// Scenario: epic G-1 (single in_progress) + human-only approval.
func TestParityEpicG1AndApproval(t *testing.T) {
	s := newKbStack(t)
	ctx := context.Background()
	_, _ = s.epic.Create(ctx, "EP-1", "E1", "d", kanban.PriorityHigh)
	_, _ = s.epic.Create(ctx, "EP-2", "E2", "d", kanban.PriorityHigh)

	if err := s.epic.Start(ctx, "EP-1"); err != nil {
		t.Fatalf("start EP-1: %v", err)
	}
	if err := s.epic.Start(ctx, "EP-2"); !errors.Is(err, kanban.ErrEpicInProgress) {
		t.Errorf("G-1: want ErrEpicInProgress, got %v", err)
	}
	if err := s.epic.Complete(ctx, "EP-1"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := s.epic.Approve(ctx, "EP-1", false); !errors.Is(err, kanban.ErrApprovalRequired) {
		t.Errorf("non-human approve: want ErrApprovalRequired, got %v", err)
	}
	if err := s.epic.Approve(ctx, "EP-1", true); err != nil {
		t.Fatalf("human approve: %v", err)
	}
	// EP-2 may now start.
	if err := s.epic.Start(ctx, "EP-2"); err != nil {
		t.Errorf("EP-2 start after EP-1 done: %v", err)
	}
}
