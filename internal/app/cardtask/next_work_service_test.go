// Tests for CD-KANBAN-NEXT-WORK: NextWorkService returns the unblocked
// frontier — a graph with 2 blocked units + 1 unblocked returns only the
// unblocked one — with deterministic priority ordering and WIP capping.
package cardtask

import (
	"context"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// fakeNWCards is a minimal kanban.CardReader for NextWorkService tests.
type fakeNWCards struct{ cards map[string]kanban.Card }

func (f *fakeNWCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}
func (f *fakeNWCards) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

// fakeNWSprints is a minimal kanban.SprintRepo for NextWorkService tests.
type fakeNWSprints struct{ sprints map[string]kanban.Sprint }

func (f *fakeNWSprints) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	sp, ok := f.sprints[id]
	if !ok {
		return kanban.Sprint{}, kanban.ErrNotFound
	}
	return sp, nil
}
func (f *fakeNWSprints) ListSprints(context.Context) ([]kanban.Sprint, error)         { return nil, nil }
func (f *fakeNWSprints) ListSprintsFiltered(context.Context, kanban.SprintStatus, string, int, int) ([]kanban.Sprint, int, error) {
	return nil, 0, nil
}
func (f *fakeNWSprints) SaveSprint(context.Context, kanban.Sprint) error              { return nil }
func (f *fakeNWSprints) AddDependency(context.Context, string, string) error          { return nil }
func (f *fakeNWSprints) RemoveDependency(context.Context, string, string) error       { return nil }
func (f *fakeNWSprints) AddInvariant(context.Context, string, string) error           { return nil }
func (f *fakeNWSprints) RemoveInvariant(context.Context, string, string) error        { return nil }

// fakeNWBoard is a minimal kanban.BoardRepo for NextWorkService tests.
type fakeNWBoard struct {
	board      kanban.Board
	doingCount int
}

func (f *fakeNWBoard) GetBoard(context.Context, string) (kanban.Board, error) { return f.board, nil }
func (f *fakeNWBoard) CountInColumn(_ context.Context, status kanban.CardStatus) (int, error) {
	if status == kanban.StatusDoing {
		return f.doingCount, nil
	}
	return 0, nil
}

type fakeNWClock struct{ t time.Time }

func (c fakeNWClock) Now() time.Time { return c.t }

func nwClass(id string) kanban.Card {
	return kanban.Card{ID: id, Status: kanban.StatusReady, Priority: kanban.PriorityMedium}
}

func nwTask(id, cardID string, deps ...string) domain.CardTask {
	return domain.CardTask{
		ID: id, CardID: cardID, Status: domain.StatusReady, CreatedAt: time.Time{},
		Contract: domain.TaskContract{TaskID: id, CardID: cardID, Dependencies: deps},
	}
}

func newNextWorkService(cards map[string]kanban.Card, sprints map[string]kanban.Sprint, tasks []domain.CardTask, board kanban.Board, doingCount int) *NextWorkService {
	cr := &fakeNWCards{cards: cards}
	sr := &fakeNWSprints{sprints: sprints}
	gate := kbapp.NewCardService(kbapp.CardPorts{Reader: cr, Sprints: sr}, fakeNWClock{t: time.Now()}, "WS")
	repo := &fakeRepo{tasks: tasks}
	br := &fakeNWBoard{board: board, doingCount: doingCount}
	return NewNextWorkService(repo, cr, br, gate, "WS")
}

func unlimitedBoard() kanban.Board {
	return kanban.Board{Workspace: "WS", Columns: []kanban.Column{{Status: kanban.StatusDoing, Limit: 0}}}
}

func TestNextWork_TwoBlockedOneUnblocked_ReturnsOnlyUnblocked(t *testing.T) {
	cards := map[string]kanban.Card{
		"CD-1": nwClass("CD-1"), // unblocked
		"CD-2": {ID: "CD-2", Status: kanban.StatusReady, Priority: kanban.PriorityMedium, DependsOn: []string{"CD-99"}}, // blocked: open card dep
		"CD-3": nwClass("CD-3"),
	}
	tasks := []domain.CardTask{
		nwTask("CD-1-T01", "CD-1"),
		nwTask("CD-2-T01", "CD-2"),
		nwTask("CD-3-T01", "CD-3", "CD-3-T00"), // blocked: unvalidated cardtask dependency
	}
	tasks = append(tasks, domain.CardTask{ID: "CD-3-T00", CardID: "CD-3", Status: domain.StatusDoing})

	svc := newNextWorkService(cards, nil, tasks, unlimitedBoard(), 0)
	items, err := svc.NextWork(context.Background(), "")
	if err != nil {
		t.Fatalf("NextWork: %v", err)
	}
	if len(items) != 1 || items[0].Task.ID != "CD-1-T01" {
		t.Fatalf("want only CD-1-T01 unblocked, got %+v", items)
	}
}

func TestNextWork_OpenSprintDependency_Blocked(t *testing.T) {
	cards := map[string]kanban.Card{
		"CD-1": {ID: "CD-1", Status: kanban.StatusReady, Priority: kanban.PriorityMedium, SprintID: "SP-2"},
	}
	sprints := map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1", Status: kanban.SprintPlanning}, // not yet closed
		"SP-2": {ID: "SP-2", Status: kanban.SprintActive, DependsOn: []string{"SP-1"}},
	}
	tasks := []domain.CardTask{nwTask("CD-1-T01", "CD-1")}

	svc := newNextWorkService(cards, sprints, tasks, unlimitedBoard(), 0)
	items, err := svc.NextWork(context.Background(), "")
	if err != nil {
		t.Fatalf("NextWork: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("want empty frontier while sprint dependency is open, got %+v", items)
	}
}

func TestNextWork_DeterministicPriorityOrder(t *testing.T) {
	cards := map[string]kanban.Card{
		"CD-1": {ID: "CD-1", Status: kanban.StatusReady, Priority: kanban.PriorityLow},
		"CD-2": {ID: "CD-2", Status: kanban.StatusReady, Priority: kanban.PriorityCritical},
		"CD-3": {ID: "CD-3", Status: kanban.StatusReady, Priority: kanban.PriorityHigh},
	}
	tasks := []domain.CardTask{
		nwTask("CD-1-T01", "CD-1"),
		nwTask("CD-2-T01", "CD-2"),
		nwTask("CD-3-T01", "CD-3"),
	}
	svc := newNextWorkService(cards, nil, tasks, unlimitedBoard(), 0)
	items, err := svc.NextWork(context.Background(), "")
	if err != nil {
		t.Fatalf("NextWork: %v", err)
	}
	want := []string{"CD-2-T01", "CD-3-T01", "CD-1-T01"} // critical, high, low
	if len(items) != len(want) {
		t.Fatalf("got %d items, want %d", len(items), len(want))
	}
	for i, id := range want {
		if items[i].Task.ID != id {
			t.Errorf("position %d: got %s, want %s", i, items[i].Task.ID, id)
		}
	}
}

func TestNextWork_WIPCap_TruncatesResult(t *testing.T) {
	cards := map[string]kanban.Card{
		"CD-1": nwClass("CD-1"),
		"CD-2": nwClass("CD-2"),
	}
	tasks := []domain.CardTask{
		nwTask("CD-1-T01", "CD-1"),
		nwTask("CD-2-T01", "CD-2"),
	}
	board := kanban.Board{Workspace: "WS", Columns: []kanban.Column{{Status: kanban.StatusDoing, Limit: 3}}}
	svc := newNextWorkService(cards, nil, tasks, board, 2) // 3 - 2 = 1 slot free
	items, err := svc.NextWork(context.Background(), "")
	if err != nil {
		t.Fatalf("NextWork: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("want 1 item (WIP-capped), got %d", len(items))
	}
}

func TestNextWork_AgentFilter(t *testing.T) {
	cards := map[string]kanban.Card{
		"CD-1": {ID: "CD-1", Status: kanban.StatusReady, Priority: kanban.PriorityMedium, Agent: "OTHER-AGENT"},
		"CD-2": {ID: "CD-2", Status: kanban.StatusReady, Priority: kanban.PriorityMedium}, // unassigned
	}
	tasks := []domain.CardTask{nwTask("CD-1-T01", "CD-1"), nwTask("CD-2-T01", "CD-2")}
	svc := newNextWorkService(cards, nil, tasks, unlimitedBoard(), 0)
	items, err := svc.NextWork(context.Background(), "ME")
	if err != nil {
		t.Fatalf("NextWork: %v", err)
	}
	if len(items) != 1 || items[0].Task.CardID != "CD-2" {
		t.Fatalf("want only unassigned CD-2, got %+v", items)
	}
}
