// Tests for CD-SPRINT-FORK: SprintService.Fork protects in-flight work,
// clones not-started work into a new planning sprint, and inserts an
// emergency sprint that jumps the queue.
package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestFork_SplitsInFlightFromNotStarted(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)

	// 2 in-flight (doing, review) + 3 not-started (backlog, grooming, ready).
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusDoing))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "SP-1", kanban.StatusReview))
	_ = cr.SaveCard(ctx, cardInSprint("CD-3", "SP-1", kanban.StatusBacklog))
	_ = cr.SaveCard(ctx, cardInSprint("CD-4", "SP-1", kanban.StatusGrooming))
	_ = cr.SaveCard(ctx, cardInSprint("CD-5", "SP-1", kanban.StatusReady))

	result, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "finish planned work", "SP-1-EMERGENCY", "fix prod P0")
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}

	if got := []string{"CD-1", "CD-2"}; !equalStrings(result.InFlight, got) {
		t.Errorf("InFlight = %v, want %v", result.InFlight, got)
	}
	if got := []string{"CD-3", "CD-4", "CD-5"}; !equalStrings(result.Migrated, got) {
		t.Errorf("Migrated = %v, want %v", result.Migrated, got)
	}

	// Current sprint stays active, untouched.
	live, _ := sr.GetSprint(ctx, "SP-1")
	if live.Status != kanban.SprintActive {
		t.Errorf("SP-1 status = %v, want active (fork must not close it)", live.Status)
	}
	for _, id := range []string{"CD-1", "CD-2"} {
		c, _ := cr.GetCard(ctx, id)
		if c.SprintID != "SP-1" {
			t.Errorf("in-flight card %s.SprintID = %q, want SP-1 (untouched)", id, c.SprintID)
		}
	}
	for _, id := range []string{"CD-3", "CD-4", "CD-5"} {
		c, _ := cr.GetCard(ctx, id)
		if c.SprintID != "SP-1-CLONE" {
			t.Errorf("not-started card %s.SprintID = %q, want SP-1-CLONE", id, c.SprintID)
		}
	}

	// Clone and emergency exist, planning, correctly linked.
	clone, err := sr.GetSprint(ctx, "SP-1-CLONE")
	if err != nil {
		t.Fatalf("clone not created: %v", err)
	}
	if clone.Status != kanban.SprintPlanning {
		t.Errorf("clone status = %v, want planning", clone.Status)
	}
	if len(clone.DependsOn) != 1 || clone.DependsOn[0] != "SP-1-EMERGENCY" {
		t.Errorf("clone.DependsOn = %v, want [SP-1-EMERGENCY]", clone.DependsOn)
	}
	emergency, err := sr.GetSprint(ctx, "SP-1-EMERGENCY")
	if err != nil {
		t.Fatalf("emergency not created: %v", err)
	}
	if emergency.Status != kanban.SprintPlanning {
		t.Errorf("emergency status = %v, want planning", emergency.Status)
	}
	if len(emergency.DependsOn) != 0 {
		t.Errorf("emergency.DependsOn = %v, want empty (jumps the queue)", emergency.DependsOn)
	}
	if emergency.Goal != "fix prod P0" {
		t.Errorf("emergency.Goal = %q, want %q", emergency.Goal, "fix prod P0")
	}
}

func TestFork_TerminalCardsUntouched(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusDone))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "SP-1", kanban.StatusDiscarded))
	_ = cr.SaveCard(ctx, cardInSprint("CD-3", "SP-1", kanban.StatusReady))

	result, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "goal", "SP-1-EMERGENCY", "goal2")
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if len(result.InFlight) != 0 || !equalStrings(result.Migrated, []string{"CD-3"}) {
		t.Errorf("done/discarded must be neither in-flight nor migrated; got InFlight=%v Migrated=%v", result.InFlight, result.Migrated)
	}
	for _, id := range []string{"CD-1", "CD-2"} {
		c, _ := cr.GetCard(ctx, id)
		if c.SprintID != "SP-1" {
			t.Errorf("terminal card %s.SprintID = %q, want unchanged SP-1", id, c.SprintID)
		}
	}
}

func TestFork_BlockedCardTreatedAsInFlight(t *testing.T) {
	ctx := context.Background()
	svc, sr, cr := newSwapSvc()
	clk := newClock()

	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	_ = cr.SaveCard(ctx, cardInSprint("CD-1", "SP-1", kanban.StatusBlocked))
	_ = cr.SaveCard(ctx, cardInSprint("CD-2", "SP-1", kanban.StatusTested))

	result, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "goal", "SP-1-EMERGENCY", "goal2")
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if !equalStrings(result.InFlight, []string{"CD-1", "CD-2"}) {
		t.Errorf("blocked/tested must be in-flight, got %v", result.InFlight)
	}
}

func TestFork_NotActiveSprint_Rejected(t *testing.T) {
	ctx := context.Background()
	svc, sr, _ := newSwapSvc()
	clk := newClock()
	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	_ = sr.SaveSprint(ctx, sp) // planning, never activated

	_, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "goal", "SP-1-EMERGENCY", "goal2")
	if !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Fatalf("want ErrInvalidTransition forking a non-active sprint, got %v", err)
	}
}

func TestFork_EmptyGoal_Rejected(t *testing.T) {
	ctx := context.Background()
	svc, sr, _ := newSwapSvc()
	clk := newClock()
	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)

	if _, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "", "SP-1-EMERGENCY", "goal2"); !errors.Is(err, kanban.ErrSprintGoalRequired) {
		t.Fatalf("want ErrSprintGoalRequired for empty cloneGoal, got %v", err)
	}
	if _, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "goal", "SP-1-EMERGENCY", ""); !errors.Is(err, kanban.ErrSprintGoalRequired) {
		t.Fatalf("want ErrSprintGoalRequired for empty emergencyGoal, got %v", err)
	}
}

func TestFork_CloneIDCollision_Rejected(t *testing.T) {
	ctx := context.Background()
	svc, sr, _ := newSwapSvc()
	clk := newClock()
	sp, _ := kanban.NewSprint("SP-1", "S1", "deliver X", 1, clk.Now())
	sp.Status = kanban.SprintActive
	_ = sr.SaveSprint(ctx, sp)
	existing, _ := kanban.NewSprint("SP-1-CLONE", "taken", "goal", 0, clk.Now())
	_ = sr.SaveSprint(ctx, existing)

	if _, err := svc.Fork(ctx, "SP-1", "SP-1-CLONE", "goal", "SP-1-EMERGENCY", "goal2"); !errors.Is(err, kanban.ErrSprintAlreadyExists) {
		t.Fatalf("want ErrSprintAlreadyExists for colliding clone id, got %v", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
