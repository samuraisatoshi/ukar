package kbapp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)


// fixedClock is a deterministic Clock for tests.
type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func newClock() fixedClock { return fixedClock{t: time.Unix(1700000000, 0).UTC()} }

// ---------------------------------------------------------------------------
// fakeCardRepo — in-memory implementation of every card port.
// ---------------------------------------------------------------------------

type fakeCardRepo struct {
	cards  map[string]kanban.Card
	seqNum int
}

func newFakeCardRepo() *fakeCardRepo { return &fakeCardRepo{cards: map[string]kanban.Card{}} }

// seedCard saves a minimal valid card with the given ID into cr, for tests
// that only need the card to exist (e.g. gate operations check card
// existence first) and don't care about its other fields.
func seedCard(t *testing.T, cr *fakeCardRepo, id string) {
	t.Helper()
	c, err := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
	if err != nil {
		t.Fatalf("seedCard %s: %v", id, err)
	}
	if err := cr.SaveCard(context.Background(), c); err != nil {
		t.Fatalf("seedCard %s save: %v", id, err)
	}
}


func (f *fakeCardRepo) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}

func (f *fakeCardRepo) ListCards(_ context.Context, flt kanban.CardFilter) ([]kanban.Card, error) {
	out := make([]kanban.Card, 0)
	for _, c := range f.cards {
		if flt.Status != "" && c.Status != flt.Status {
			continue
		}
		if !flt.IncludeDone && (c.Status == kanban.StatusDone || c.Status == kanban.StatusDiscarded) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *fakeCardRepo) CountByStatus(_ context.Context, status kanban.CardStatus) (int, error) {
	n := 0
	for _, c := range f.cards {
		if c.Status == status {
			n++
		}
	}
	return n, nil
}

func (f *fakeCardRepo) ByStatus(ctx context.Context, status kanban.CardStatus) ([]kanban.Card, error) {
	return f.ListCards(ctx, kanban.CardFilter{Status: status, IncludeDone: true})
}

func (f *fakeCardRepo) BySprint(_ context.Context, sprintID string) ([]kanban.Card, error) {
	out := make([]kanban.Card, 0)
	for _, c := range f.cards {
		if c.SprintID == sprintID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeCardRepo) ByEpic(_ context.Context, epicID string) ([]kanban.Card, error) {
	out := make([]kanban.Card, 0)
	for _, c := range f.cards {
		if c.EpicID == epicID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeCardRepo) SaveCard(_ context.Context, c kanban.Card) error {
	f.cards[c.ID] = c
	return nil
}

func (f *fakeCardRepo) GenerateCardID(_ context.Context) (string, error) {
	f.seqNum++
	return fmt.Sprintf("FAKE-%d", f.seqNum), nil
}


func (f *fakeCardRepo) MoveCard(_ context.Context, id string, to kanban.CardStatus) error {
	c, ok := f.cards[id]
	if !ok {
		return kanban.ErrNotFound
	}
	c.Status = to
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) DeleteCard(_ context.Context, id string) error {
	delete(f.cards, id)
	return nil
}

func (f *fakeCardRepo) SetGitState(_ context.Context, id string, phase kanban.GitPhase, branch string) error {
	c, ok := f.cards[id]
	if !ok {
		return kanban.ErrNotFound
	}
	c.GitPhase, c.Branch = phase, branch
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) AddCriterion(_ context.Context, id, description string) error {
	c, ok := f.cards[id]
	if !ok {
		return kanban.ErrNotFound
	}
	c.Criteria = append(c.Criteria, kanban.Criterion{Description: description})
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) MeetCriterion(_ context.Context, id string, index int) error {
	c, ok := f.cards[id]
	if !ok || index < 0 || index >= len(c.Criteria) {
		return kanban.ErrNotFound
	}
	c.Criteria[index].Met = true
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) AddDependency(_ context.Context, id, dependsOn string) error {
	c := f.cards[id]
	c.DependsOn = append(c.DependsOn, dependsOn)
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) RemoveDependency(_ context.Context, id, dependsOn string) error {
	c, ok := f.cards[id]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(c.DependsOn))
	for _, d := range c.DependsOn {
		if d != dependsOn {
			out = append(out, d)
		}
	}
	c.DependsOn = out
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) AddBlock(_ context.Context, id, blocked string) error {
	c := f.cards[id]
	c.Blocks = append(c.Blocks, blocked)
	f.cards[id] = c
	return nil
}

func (f *fakeCardRepo) RemoveBlock(_ context.Context, id, blocked string) error { return nil }

// ---------------------------------------------------------------------------
// fakeBoardRepo — configurable WIP limits + count delegate.
// ---------------------------------------------------------------------------

type fakeBoardRepo struct {
	board  kanban.Board
	counts map[kanban.CardStatus]int
}

func (f *fakeBoardRepo) GetBoard(_ context.Context, _ string) (kanban.Board, error) {
	return f.board, nil
}

func (f *fakeBoardRepo) CountInColumn(_ context.Context, status kanban.CardStatus) (int, error) {
	return f.counts[status], nil
}

// ---------------------------------------------------------------------------
// fakeSprintRepo / fakeEpicRepo / fakeGateRepo
// ---------------------------------------------------------------------------

type fakeSprintRepo struct{ sprints map[string]kanban.Sprint }

func newFakeSprintRepo() *fakeSprintRepo { return &fakeSprintRepo{sprints: map[string]kanban.Sprint{}} }

func (f *fakeSprintRepo) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	s, ok := f.sprints[id]
	if !ok {
		return kanban.Sprint{}, kanban.ErrNotFound
	}
	return s, nil
}

func (f *fakeSprintRepo) ListSprints(_ context.Context) ([]kanban.Sprint, error) {
	out := make([]kanban.Sprint, 0, len(f.sprints))
	for _, s := range f.sprints {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeSprintRepo) ListSprintsFiltered(_ context.Context, status kanban.SprintStatus, q string, limit, offset int) ([]kanban.Sprint, int, error) {
	all, _ := f.ListSprints(context.Background())
	filtered := make([]kanban.Sprint, 0, len(all))
	for _, s := range all {
		if status != "" && s.Status != status {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(s.Name), strings.ToLower(q)) && !strings.Contains(strings.ToLower(s.ID), strings.ToLower(q)) {
			continue
		}
		filtered = append(filtered, s)
	}
	total := len(filtered)
	if offset > 0 && offset < len(filtered) {
		filtered = filtered[offset:]
	} else if offset >= len(filtered) {
		filtered = nil
	}
	if limit > 0 && limit < len(filtered) {
		filtered = filtered[:limit]
	}
	return filtered, total, nil
}

func (f *fakeSprintRepo) SaveSprint(_ context.Context, s kanban.Sprint) error {
	f.sprints[s.ID] = s
	return nil
}

func (f *fakeSprintRepo) AddDependency(_ context.Context, sprintID, dependsOn string) error {
	s := f.sprints[sprintID]
	for _, d := range s.DependsOn {
		if d == dependsOn {
			return nil
		}
	}
	s.DependsOn = append(s.DependsOn, dependsOn)
	f.sprints[sprintID] = s
	return nil
}

func (f *fakeSprintRepo) RemoveDependency(_ context.Context, sprintID, dependsOn string) error {
	s := f.sprints[sprintID]
	out := s.DependsOn[:0]
	for _, d := range s.DependsOn {
		if d != dependsOn {
			out = append(out, d)
		}
	}
	s.DependsOn = out
	f.sprints[sprintID] = s
	return nil
}

func (f *fakeSprintRepo) AddInvariant(_ context.Context, sprintID, invariant string) error {
	if invariant == "" {
		return kanban.ErrEmptyInvariant
	}
	s := f.sprints[sprintID]
	for _, i := range s.Invariants {
		if i == invariant {
			return nil
		}
	}
	s.Invariants = append(s.Invariants, invariant)
	f.sprints[sprintID] = s
	return nil
}

func (f *fakeSprintRepo) RemoveInvariant(_ context.Context, sprintID, invariant string) error {
	s := f.sprints[sprintID]
	out := s.Invariants[:0]
	for _, i := range s.Invariants {
		if i != invariant {
			out = append(out, i)
		}
	}
	s.Invariants = out
	f.sprints[sprintID] = s
	return nil
}

type fakeEpicRepo struct{ epics map[string]kanban.Epic }

func newFakeEpicRepo() *fakeEpicRepo { return &fakeEpicRepo{epics: map[string]kanban.Epic{}} }

func (f *fakeEpicRepo) GetEpic(_ context.Context, id string) (kanban.Epic, error) {
	e, ok := f.epics[id]
	if !ok {
		return kanban.Epic{}, kanban.ErrNotFound
	}
	return e, nil
}

func (f *fakeEpicRepo) ListEpics(_ context.Context) ([]kanban.Epic, error) {
	out := make([]kanban.Epic, 0, len(f.epics))
	for _, e := range f.epics {
		out = append(out, e)
	}
	return out, nil
}

func (f *fakeEpicRepo) SaveEpic(_ context.Context, e kanban.Epic) error {
	f.epics[e.ID] = e
	return nil
}

func (f *fakeEpicRepo) CountByStatus(_ context.Context, status kanban.EpicStatus) (int, error) {
	n := 0
	for _, e := range f.epics {
		if e.Status == status {
			n++
		}
	}
	return n, nil
}

func (f *fakeEpicRepo) DeleteEpic(_ context.Context, id string) error {
	delete(f.epics, id)
	return nil
}

// conflictEpicRepo mirrors the migration-0027 partial unique index in memory:
// SaveEpic rejects a second in_progress epic per workspace with
// kanban.ErrEpicInProgress, and CountByStatus always reports zero in_progress
// epics — holding the count-then-save TOCTOU window open. This lets a test
// assert that the save-time invariant (the DB guarantee) decides a concurrent
// race, not the racy pre-count. All access is mutex-guarded so the fake is
// safe under `go test -race`.
type conflictEpicRepo struct {
	mu    sync.Mutex
	epics map[string]kanban.Epic
}

func newConflictEpicRepo() *conflictEpicRepo {
	return &conflictEpicRepo{epics: map[string]kanban.Epic{}}
}

func (f *conflictEpicRepo) GetEpic(_ context.Context, id string) (kanban.Epic, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.epics[id]
	if !ok {
		return kanban.Epic{}, kanban.ErrNotFound
	}
	return e, nil
}

func (f *conflictEpicRepo) ListEpics(_ context.Context) ([]kanban.Epic, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]kanban.Epic, 0, len(f.epics))
	for _, e := range f.epics {
		out = append(out, e)
	}
	return out, nil
}

func (f *conflictEpicRepo) SaveEpic(_ context.Context, e kanban.Epic) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e.Status == kanban.EpicInProgress {
		for id, ex := range f.epics {
			if id != e.ID && ex.Status == kanban.EpicInProgress {
				return kanban.ErrEpicInProgress
			}
		}
	}
	f.epics[e.ID] = e
	return nil
}

// CountByStatus always reports zero, simulating the race window where two
// concurrent Starts both read the board as having no in_progress epic.
func (f *conflictEpicRepo) CountByStatus(_ context.Context, _ kanban.EpicStatus) (int, error) {
	return 0, nil
}

func (f *conflictEpicRepo) DeleteEpic(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.epics, id)
	return nil
}

type fakeGateRepo struct{ gates map[string][]kanban.Gate }

func newFakeGateRepo() *fakeGateRepo { return &fakeGateRepo{gates: map[string][]kanban.Gate{}} }

func (f *fakeGateRepo) SaveGate(_ context.Context, g kanban.Gate) error {
	list := f.gates[g.CardID]
	for i, ex := range list {
		if ex.Phase == g.Phase && ex.Name == g.Name {
			list[i] = g
			f.gates[g.CardID] = list
			return nil
		}
	}
	f.gates[g.CardID] = append(list, g)
	return nil
}

func (f *fakeGateRepo) ListGates(_ context.Context, cardID string) ([]kanban.Gate, error) {
	return f.gates[cardID], nil
}

func (f *fakeGateRepo) ListGatesByPhase(_ context.Context, cardID, phase string) ([]kanban.Gate, error) {
	out := make([]kanban.Gate, 0)
	for _, g := range f.gates[cardID] {
		if g.Phase == phase {
			out = append(out, g)
		}
	}
	return out, nil
}
