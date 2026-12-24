package kbhttp

// rc_harness_test.go — in-memory fixtures for the receipt contract tests
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT): one mux with every kanban/cardtask route.

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"sync"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

var (
	rcT0 = time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	rcT1 = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	rcT2 = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
)

const rcWS = "WS-RC"

// rcCards is an in-memory kanban.CardReader.
type rcCards struct{ cards map[string]kanban.Card }

func (c *rcCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	card, ok := c.cards[id]
	if !ok {
		return kanban.Card{}, fmt.Errorf("card %s: %w", id, kanban.ErrNotFound)
	}
	return card, nil
}

func (c *rcCards) ListCards(_ context.Context, f kanban.CardFilter) ([]kanban.Card, error) {
	ids := make([]string, 0, len(c.cards))
	for id := range c.cards {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := []kanban.Card{}
	for _, id := range ids {
		card := c.cards[id]
		if f.Status != "" && card.Status != f.Status {
			continue
		}
		if f.Status == "" && !f.IncludeDone && (card.Status == kanban.StatusDone || card.Status == kanban.StatusDiscarded) {
			continue
		}
		out = append(out, card)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out, nil
}

// rcCardSvc applies each card mutation to rcCards, so the content rev moves.
// A missing card is a silent success (read-back failure test).
type rcCardSvc struct {
	CardSvc
	cards *rcCards
}

func (s rcCardSvc) edit(id string, f func(c *kanban.Card)) error {
	if c, ok := s.cards.cards[id]; ok {
		f(&c)
		s.cards.cards[id] = c
	}
	return nil
}

func (s rcCardSvc) Move(_ context.Context, id string, to kanban.CardStatus) error {
	return s.edit(id, func(c *kanban.Card) { c.Status = to })
}
func (s rcCardSvc) MoveForced(context.Context, string) error { return nil }
func (s rcCardSvc) Assign(_ context.Context, id, agent string) error {
	return s.edit(id, func(c *kanban.Card) { c.Agent = agent })
}
func (s rcCardSvc) AssignSprint(_ context.Context, id, sp string) error {
	return s.edit(id, func(c *kanban.Card) { c.SprintID = sp })
}
func (s rcCardSvc) AssignEpic(_ context.Context, id, ep string) error {
	return s.edit(id, func(c *kanban.Card) { c.EpicID = ep })
}
func (s rcCardSvc) AddCriterion(_ context.Context, id, d string) error {
	return s.edit(id, func(c *kanban.Card) { c.Criteria = append(c.Criteria, kanban.Criterion{Description: d}) })
}
func (s rcCardSvc) MeetCriterion(_ context.Context, id string, i int) error {
	return s.edit(id, func(c *kanban.Card) {
		crit := append([]kanban.Criterion(nil), c.Criteria...)
		if i >= 0 && i < len(crit) {
			crit[i].Met = true
		}
		c.Criteria = crit
	})
}
func (s rcCardSvc) DependsOn(_ context.Context, id, dep string) error {
	return s.edit(id, func(c *kanban.Card) { c.DependsOn = append(append([]string(nil), c.DependsOn...), dep) })
}
func (s rcCardSvc) FieldSet(_ context.Context, id, key, v string) error {
	return s.edit(id, func(c *kanban.Card) { c.Metadata = map[string]string{key: v} })
}
func (s rcCardSvc) ArrayOp(_ context.Context, id, _, _, v string, _ int) error {
	return s.edit(id, func(c *kanban.Card) { c.Criteria = append(c.Criteria, kanban.Criterion{Description: v}) })
}
func (s rcCardSvc) Update(_ context.Context, id, title, desc string, _ kanban.Priority) error {
	return s.edit(id, func(c *kanban.Card) { c.Title, c.Description = title, desc })
}
func (s rcCardSvc) List(ctx context.Context, f kanban.CardFilter) ([]kanban.Card, error) {
	return s.cards.ListCards(ctx, f)
}

// rcSprintSvc applies sprint lifecycle calls to rcSprints.
type rcSprintSvc struct {
	SprintSvc
	sprints *rcSprints
}

func (s rcSprintSvc) setStatus(id string, st kanban.SprintStatus) error {
	for i := range s.sprints.list {
		if s.sprints.list[i].ID == id {
			s.sprints.list[i].Status = st
		}
	}
	return nil
}
func (s rcSprintSvc) Activate(_ context.Context, id string) error {
	return s.setStatus(id, kanban.SprintActive)
}
func (s rcSprintSvc) Close(_ context.Context, id string) error {
	return s.setStatus(id, kanban.SprintClosed)
}
func (s rcSprintSvc) Get(ctx context.Context, id string) (kanban.Sprint, error) {
	return s.sprints.GetSprint(ctx, id)
}
func (rcSprintSvc) Metrics(context.Context, string) (kbapp.SprintMetrics, error) {
	return kbapp.SprintMetrics{}, nil
}

// rcSprints is an in-memory kanban.SprintRepo (reads only).
type rcSprints struct {
	kanban.SprintRepo
	list []kanban.Sprint
}

func (s *rcSprints) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	for _, sp := range s.list {
		if sp.ID == id {
			return sp, nil
		}
	}
	return kanban.Sprint{}, fmt.Errorf("sprint %s: %w", id, kanban.ErrNotFound)
}

func (s *rcSprints) ListSprints(context.Context) ([]kanban.Sprint, error) {
	return append([]kanban.Sprint(nil), s.list...), nil
}

func (s *rcSprints) ListSprintsFiltered(_ context.Context, st kanban.SprintStatus, _ string, limit, offset int) ([]kanban.Sprint, int, error) {
	kept := []kanban.Sprint{}
	for _, sp := range s.list {
		if st == "" || sp.Status == st {
			kept = append(kept, sp)
		}
	}
	total := len(kept)
	if offset > total {
		offset = total
	}
	kept = kept[offset:]
	if limit > 0 && limit < len(kept) {
		kept = kept[:limit]
	}
	return kept, total, nil
}

// rcGov answers gate mutations with success.
type rcGov struct{ GovSvc }

func (rcGov) PassGate(context.Context, string, string, string, string) error { return nil }
func (rcGov) FailGate(context.Context, string, string, string, string) error { return nil }
func (rcGov) SkipGate(context.Context, string, string, string, string) error { return nil }

// rcTaskStore is a complete in-memory CardTaskRepository.
type rcTaskStore struct {
	mu    sync.Mutex
	tasks map[string]domain.CardTask
}

func (s *rcTaskStore) Save(_ context.Context, t domain.CardTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[t.ID]; ok {
		return fmt.Errorf("task %s: %w", t.ID, domain.ErrDuplicate)
	}
	s.tasks[t.ID] = t
	return nil
}

func (s *rcTaskStore) Update(_ context.Context, t domain.CardTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[t.ID]; !ok {
		return fmt.Errorf("task %s: %w", t.ID, domain.ErrNotFound)
	}
	s.tasks[t.ID] = t
	return nil
}

func (s *rcTaskStore) Get(_ context.Context, id string) (domain.CardTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return domain.CardTask{}, fmt.Errorf("task %s: %w", id, domain.ErrNotFound)
	}
	return t, nil
}

func (s *rcTaskStore) sorted(keep func(domain.CardTask) bool) []domain.CardTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []domain.CardTask{}
	for _, t := range s.tasks {
		if keep(t) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *rcTaskStore) ListByCard(_ context.Context, cardID string) ([]domain.CardTask, error) {
	return s.sorted(func(t domain.CardTask) bool { return t.CardID == cardID }), nil
}

func (s *rcTaskStore) ListByStatus(_ context.Context, st domain.TaskStatus) ([]domain.CardTask, error) {
	return s.sorted(func(t domain.CardTask) bool { return t.Status == st }), nil
}

func (s *rcTaskStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tasks, id)
	return nil
}

func (s *rcTaskStore) AllValidated(ctx context.Context, cardID string) (bool, error) {
	tasks, _ := s.ListByCard(ctx, cardID)
	if len(tasks) == 0 {
		return false, nil
	}
	for _, t := range tasks {
		if t.Status != domain.StatusValidated && t.Status != domain.StatusIntegrated {
			return false, nil
		}
	}
	return true, nil
}

// rcOtherWS holds objects with the same ids and other content (cross-workspace tests).
const rcOtherWS = "WS-OTHER"

// rcFixture is one isolated server with its stores, per workspace.
type rcFixture struct {
	mux          *http.ServeMux
	cards        *rcCards
	sprints      *rcSprints
	tasks        *rcTaskStore
	otherCards   *rcCards
	otherSprints *rcSprints
	otherTasks   *rcTaskStore
}

func rcCard(id string, st kanban.CardStatus) kanban.Card {
	last := rcT2
	return kanban.Card{
		ID: id, WorkspaceID: rcWS, Title: "Receipt fixture " + id, Description: "SECRET-CARD-DESCRIPTION",
		Status: st, Priority: kanban.PriorityHigh, EpicID: "EP-RC", SprintID: "SP-RC",
		Criteria: []kanban.Criterion{
			{Description: "SECRET-CRITERION-ALPHA", Met: true},
			{Description: "SECRET-CRITERION-BETA"},
		},
		CreatedAt: rcT0, StartedAt: rcT1, LastTransitionAt: &last,
	}
}

func rcTask(t *testing.T, id, cardID string, st domain.TaskStatus) domain.CardTask {
	t.Helper()
	ct, err := domain.NewCardTask(id, domain.TaskContract{
		TaskID: id, CardID: cardID, CardSummary: "SECRET-CARD-SUMMARY",
		Unit:               domain.Unit{Type: domain.UnitClass, Name: "ReceiptUnit"},
		AcceptanceCriteria: []string{"SECRET-TASK-AC"},
	}, rcT0)
	if err != nil {
		t.Fatalf("NewCardTask %s: %v", id, err)
	}
	ct.Status = st
	if st != domain.StatusDraft && st != domain.StatusReady {
		ct.StartedAt = rcT1
	}
	if st == domain.StatusValidated {
		ct.ValidatedAt = rcT2
	}
	return ct
}

func rcSprintList(planName string) []kanban.Sprint {
	return []kanban.Sprint{
		{ID: "SP-OLD", Name: "Old", Goal: "g", Status: kanban.SprintClosed, CreatedAt: rcT0, StartedAt: rcT0, ClosedAt: rcT1},
		{ID: "SP-RC", Name: "Receipt sprint", Goal: "receipt fixture goal", Status: kanban.SprintActive, CreatedAt: rcT0, StartedAt: rcT1},
		{ID: "SP-PLAN", Name: planName, Goal: "g", Status: kanban.SprintPlanning, CreatedAt: rcT2},
	}
}

func rcTaskStoreOf(t *testing.T, tasks ...domain.CardTask) *rcTaskStore {
	store := &rcTaskStore{tasks: map[string]domain.CardTask{}}
	for _, task := range tasks {
		store.tasks[task.ID] = task
	}
	return store
}

func newRCFixture(t *testing.T) *rcFixture {
	t.Helper()
	cards := &rcCards{cards: map[string]kanban.Card{
		"CD-RC-1":    rcCard("CD-RC-1", kanban.StatusDoing),
		"CD-RC-9":    rcCard("CD-RC-9", kanban.StatusDoing),
		"CD-RC-DONE": rcCard("CD-RC-DONE", kanban.StatusDone),
	}}
	other := rcCard("CD-RC-1", kanban.StatusReady)
	other.WorkspaceID, other.Title = rcOtherWS, "Other workspace card"
	f := &rcFixture{
		cards: cards, sprints: &rcSprints{list: rcSprintList("Planned")},
		tasks: rcTaskStoreOf(t,
			rcTask(t, "CT-RC-1", "CD-RC-1", domain.StatusDraft),
			rcTask(t, "CT-RC-2", "CD-RC-1", domain.StatusDoing),
			rcTask(t, "CT-RC-9A", "CD-RC-9", domain.StatusValidated),
			rcTask(t, "CT-RC-9B", "CD-RC-9", domain.StatusValidated)),
		otherCards:   &rcCards{cards: map[string]kanban.Card{"CD-RC-1": other}},
		otherSprints: &rcSprints{list: rcSprintList("Other plan")},
		otherTasks: rcTaskStoreOf(t,
			rcTask(t, "CT-RC-1", "CD-RC-1", domain.StatusDoing),
			rcTask(t, "CT-RC-2", "CD-RC-1", domain.StatusValidated)),
	}
	repoFor := func(ws string) domain.CardTaskRepository {
		if ws == rcOtherWS {
			return f.otherTasks
		}
		return f.tasks
	}
	cardsOf := func(ws string) *rcCards {
		if ws == rcOtherWS {
			return f.otherCards
		}
		return f.cards
	}
	sprintsOf := func(ws string) *rcSprints {
		if ws == rcOtherWS {
			return f.otherSprints
		}
		return f.sprints
	}
	cardsFor := func(ws string) kanban.CardReader { return cardsOf(ws) }

	f.mux = http.NewServeMux()
	NewKanbanHandlers(KanbanDeps{
		Card: rcCardSvc{cards: cards}, Cards: cards, Sprint: rcSprintSvc{sprints: f.sprints}, Sprints: f.sprints,
		Gov: rcGov{}, WorkspaceID: rcWS,
		CardFactory:    func(ws string) CardSvc { return rcCardSvc{cards: cardsOf(ws)} },
		CardsFactory:   cardsFor,
		SprintFactory:  func(ws string) SprintSvc { return rcSprintSvc{sprints: sprintsOf(ws)} },
		SprintsFactory: func(ws string) kanban.SprintRepo { return sprintsOf(ws) },
	}).Register(f.mux)
	ct := NewCardTaskHandlers(repoFor, rcWS)
	ct.clock = func() time.Time { return rcT2 }
	ct.Register(f.mux)
	NewCardTaskValidateHandlers(cardsFor, repoFor).Register(f.mux)
	NewCardTaskDecomposeHandlers(cardsFor, repoFor).Register(f.mux)
	return f
}

// post sends body to path and returns status and raw body.
func (f *rcFixture) post(t *testing.T, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("X-Ukar-Workspace", rcWS)
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

var rcTimestampRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)

// rcNormalize replaces wall-clock timestamps that a service takes from time.Now.
func rcNormalize(s string) string { return rcTimestampRE.ReplaceAllString(s, "<TS>") }
