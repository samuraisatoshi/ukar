package dmapp

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// gxFakeEpics — in-memory kanban.EpicRepo for DocCorrelationService tests.
type gxFakeEpics struct{ items []kanban.Epic }

var _ kanban.EpicRepo = (*gxFakeEpics)(nil)

func (f *gxFakeEpics) GetEpic(_ context.Context, id string) (kanban.Epic, error) {
	for _, e := range f.items {
		if e.ID == id {
			return e, nil
		}
	}
	return kanban.Epic{}, kanban.ErrNotFound
}
func (f *gxFakeEpics) ListEpics(_ context.Context) ([]kanban.Epic, error) { return f.items, nil }
func (f *gxFakeEpics) SaveEpic(_ context.Context, e kanban.Epic) error    { return nil }
func (f *gxFakeEpics) CountByStatus(_ context.Context, status kanban.EpicStatus) (int, error) {
	n := 0
	for _, e := range f.items {
		if e.Status == status {
			n++
		}
	}
	return n, nil
}
func (f *gxFakeEpics) DeleteEpic(_ context.Context, _ string) error { return nil }

// gxFakeCards — in-memory kanban.CardReader for DocCorrelationService tests.
type gxFakeCards struct{ items []kanban.Card }

var _ kanban.CardReader = (*gxFakeCards)(nil)

func (f *gxFakeCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	for _, c := range f.items {
		if c.ID == id {
			return c, nil
		}
	}
	return kanban.Card{}, kanban.ErrNotFound
}
func (f *gxFakeCards) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return f.items, nil
}

// gxFakeCardTasks — in-memory cardtask.CardTaskRepository for
// DocCorrelationService tests. Only ListByCard is exercised.
type gxFakeCardTasks struct{ byCard map[string][]cardtask.CardTask }

var _ cardtask.CardTaskRepository = (*gxFakeCardTasks)(nil)

func (f *gxFakeCardTasks) Save(_ context.Context, _ cardtask.CardTask) error   { return nil }
func (f *gxFakeCardTasks) Update(_ context.Context, _ cardtask.CardTask) error { return nil }
func (f *gxFakeCardTasks) Get(_ context.Context, taskID string) (cardtask.CardTask, error) {
	for _, tasks := range f.byCard {
		for _, t := range tasks {
			if t.ID == taskID {
				return t, nil
			}
		}
	}
	return cardtask.CardTask{}, cardtask.ErrNotFound
}
func (f *gxFakeCardTasks) ListByCard(_ context.Context, cardID string) ([]cardtask.CardTask, error) {
	return f.byCard[cardID], nil
}
func (f *gxFakeCardTasks) ListByStatus(_ context.Context, status cardtask.TaskStatus) ([]cardtask.CardTask, error) {
	var out []cardtask.CardTask
	for _, tasks := range f.byCard {
		for _, t := range tasks {
			if t.Status == status {
				out = append(out, t)
			}
		}
	}
	return out, nil
}
func (f *gxFakeCardTasks) Delete(_ context.Context, _ string) error { return nil }
func (f *gxFakeCardTasks) AllValidated(_ context.Context, _ string) (bool, error) {
	return true, nil
}

func gxCard(id, title, desc string, createdAt time.Time) kanban.Card {
	return kanban.Card{ID: id, Title: title, Description: desc, CreatedAt: createdAt}
}

func gxDocSvc(epics []kanban.Epic, cards []kanban.Card, tasksByCard map[string][]cardtask.CardTask) *DocCorrelationService {
	if tasksByCard == nil {
		tasksByCard = map[string][]cardtask.CardTask{}
	}
	return NewDocCorrelationService(
		func(string) kanban.EpicRepo { return &gxFakeEpics{items: epics} },
		func(string) kanban.CardReader { return &gxFakeCards{items: cards} },
		func(string) cardtask.CardTaskRepository { return &gxFakeCardTasks{byCard: tasksByCard} },
	)
}

func TestDocCorrelationService_Annotate_NodeWithNoMatch(t *testing.T) {
	svc := gxDocSvc(nil, []kanban.Card{
		gxCard("CD-1", "Fix unrelated thing", "touches internal/other/place.go", time.Now()),
	}, nil)
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got, err := svc.Annotate(context.Background(), "ws-test", nodes, DocCorrelationOptions{})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if len(got[0].Docs) != 0 || got[0].DocsOmitted != 0 {
		t.Errorf("want no docs/no omitted, got docs=%+v omitted=%d", got[0].Docs, got[0].DocsOmitted)
	}
}

func TestDocCorrelationService_Annotate_NodeWithFewMatches(t *testing.T) {
	now := time.Now()
	svc := gxDocSvc(
		[]kanban.Epic{{ID: "EP-1", Title: "Kanban write integrity", Description: "internal/app/kanban guards", CreatedAt: now}},
		[]kanban.Card{gxCard("CD-1", "Fix upsert guard", "internal/app/kanban/card_service.go rejects existing id", now)},
		nil,
	)
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got, err := svc.Annotate(context.Background(), "ws-test", nodes, DocCorrelationOptions{})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if len(got[0].Docs) != 2 {
		t.Fatalf("want 2 docs (1 epic + 1 card), got %d: %+v", len(got[0].Docs), got[0].Docs)
	}
	if got[0].DocsOmitted != 0 {
		t.Errorf("want 0 omitted, got %d", got[0].DocsOmitted)
	}
	types := map[string]bool{}
	for _, d := range got[0].Docs {
		types[d.Type] = true
		if d.HTML == "" {
			t.Errorf("doc %s: HTML must be non-empty rendered markdown", d.ID)
		}
	}
	if !types["epic"] || !types["card"] {
		t.Errorf("want both epic and card doc types, got %+v", got[0].Docs)
	}
}

func TestDocCorrelationService_Annotate_CapTruncatesAndReportsOmitted(t *testing.T) {
	now := time.Now()
	var cards []kanban.Card
	for i := 0; i < 15; i++ {
		cards = append(cards, gxCard(
			"CD-"+string(rune('A'+i)), "Touches kanban",
			"internal/app/kanban change", now.Add(time.Duration(i)*time.Hour),
		))
	}
	svc := gxDocSvc(nil, cards, nil)
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got, err := svc.Annotate(context.Background(), "ws-test", nodes, DocCorrelationOptions{MaxDocsPerNode: 5})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if len(got[0].Docs) != 5 {
		t.Fatalf("want exactly 5 docs (cap), got %d", len(got[0].Docs))
	}
	if got[0].DocsOmitted != 10 {
		t.Errorf("want 10 omitted (15 matches - cap 5), got %d", got[0].DocsOmitted)
	}
}

func TestDocCorrelationService_Annotate_IncludesCardTasks(t *testing.T) {
	now := time.Now()
	cards := []kanban.Card{gxCard("CD-1", "Parent card", "unrelated text", now)}
	tasks := map[string][]cardtask.CardTask{
		"CD-1": {{
			ID:     "CD-1-T01",
			CardID: "CD-1",
			Contract: cardtask.TaskContract{
				Unit:        cardtask.Unit{Name: "internal/app/kanban.write-guard"},
				CardSummary: "mentions internal/app/kanban explicitly",
			},
			CreatedAt: now,
		}},
	}
	svc := gxDocSvc(nil, cards, tasks)
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got, err := svc.Annotate(context.Background(), "ws-test", nodes, DocCorrelationOptions{})
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	found := false
	for _, d := range got[0].Docs {
		if d.Type == "cardtask" && d.ID == "CD-1-T01" {
			found = true
		}
	}
	if !found {
		t.Errorf("want cardtask CD-1-T01 correlated, got %+v", got[0].Docs)
	}
}
