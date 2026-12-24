package usermodel

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// ─── fakes ──────────────────────────────────────────────────────────────────

// fakeStore is an in-memory usermodel.Store. WithTopicLock serializes via a
// per-(workspaceID,topic) mutex distinct from the row mutex used by the
// other methods, so fn can freely call back into the store it is handed
// without deadlocking — the same non-reentrancy shape a real pgx
// transaction has (queries against the tx don't re-acquire the row lock).
type fakeStore struct {
	mu   sync.Mutex
	rows []usermodel.Observation

	partMu sync.Map // "workspaceID\x00topic" -> *sync.Mutex
}

func newFakeStore() *fakeStore { return &fakeStore{} }

func (f *fakeStore) Append(_ context.Context, o usermodel.Observation) (usermodel.Observation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, o)
	return o, nil
}

func (f *fakeStore) ListActive(_ context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []usermodel.Observation
	for _, o := range f.rows {
		if o.WorkspaceID == workspaceID && o.Topic == topic && !o.Superseded {
			out = append(out, o)
		}
	}
	return out, nil
}

func (f *fakeStore) ListHistory(_ context.Context, workspaceID, topic string) ([]usermodel.Observation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []usermodel.Observation
	for _, o := range f.rows {
		if o.WorkspaceID == workspaceID && o.Topic == topic {
			out = append(out, o)
		}
	}
	return out, nil
}

func (f *fakeStore) Supersede(_ context.Context, id, winnerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rows {
		if f.rows[i].ID == id {
			f.rows[i].Superseded = true
			f.rows[i].SupersedesID = winnerID
			return nil
		}
	}
	return usermodel.ErrObservationNotFound
}

func (f *fakeStore) partitionLock(workspaceID, topic string) *sync.Mutex {
	key := workspaceID + "\x00" + topic
	v, _ := f.partMu.LoadOrStore(key, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func (f *fakeStore) WithTopicLock(ctx context.Context, workspaceID, topic string, fn func(ctx context.Context, tx usermodel.Store) error) error {
	lock := f.partitionLock(workspaceID, topic)
	lock.Lock()
	defer lock.Unlock()
	return fn(ctx, f)
}

// fakeInference is an inference.LocalInference stub that returns a canned
// completion and records every request it received.
type fakeInference struct {
	response string
	err      error
	calls    []inference.CompletionRequest
}

func (f *fakeInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

func newTestService(store usermodel.Store, llm inference.LocalInference) *UserModelService {
	svc := NewUserModelService(store, llm)
	n := 0
	svc.idGen = func() string {
		n++
		return fmt.Sprintf("obs-%d", n)
	}
	fixed := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixed }
	return svc
}

// ─── tests ──────────────────────────────────────────────────────────────────

func TestUserModelService_Observe_PersistsCorrectly(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})
	ctx := context.Background()

	got, err := svc.Observe(ctx, "claude-code", "ws-1", "editor.tabsize",
		usermodel.ObservationPreference, "user prefers 4-space tabs", "user said so in chat", 0.8)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}

	if got.ID == "" {
		t.Fatal("expected a generated ID")
	}
	if got.HostID != "claude-code" || got.WorkspaceID != "ws-1" || got.Topic != "editor.tabsize" {
		t.Fatalf("unexpected identity fields: %+v", got)
	}
	if got.Type != usermodel.ObservationPreference || got.Claim != "user prefers 4-space tabs" || got.Confidence != 0.8 {
		t.Fatalf("unexpected content fields: %+v", got)
	}
	if got.Superseded || got.SupersedesID != "" {
		t.Fatalf("a freshly observed row must not be superseded: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("expected CreatedAt to be populated")
	}

	if len(store.rows) != 1 {
		t.Fatalf("expected exactly 1 persisted row, got %d", len(store.rows))
	}
	if store.rows[0] != got {
		t.Fatalf("persisted row does not match returned observation: stored=%+v returned=%+v", store.rows[0], got)
	}
}

func TestUserModelService_Observe_RejectsMissingTopic(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	_, err := svc.Observe(context.Background(), "claude-code", "ws-1", "",
		usermodel.ObservationPreference, "claim", "evidence", 0.5)
	if err != usermodel.ErrTopicRequired {
		t.Fatalf("expected ErrTopicRequired, got %v", err)
	}
	if len(store.rows) != 0 {
		t.Fatalf("invalid Observe must not persist anything, got %d rows", len(store.rows))
	}
}

func TestUserModelService_Reconcile_TwoConflicting_MarksLoserSuperseded(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{}) // llm swapped in per-subtest below

	loser, err := svc.Observe(context.Background(), "claude-code", "ws-1", "editor.tabsize",
		usermodel.ObservationPreference, "user prefers 2-space tabs", "older message", 0.4)
	if err != nil {
		t.Fatalf("Observe (loser): %v", err)
	}
	winnerObs, err := svc.Observe(context.Background(), "claude-code", "ws-1", "editor.tabsize",
		usermodel.ObservationCorrection, "user prefers 4-space tabs", "explicit correction", 0.9)
	if err != nil {
		t.Fatalf("Observe (winner): %v", err)
	}

	// The judge is told to pick index 1 (the second Observation returned by
	// ListActive, i.e. winnerObs, since ListActive/Append preserve insertion
	// order in fakeStore).
	svc.llm = &fakeInference{response: `{"winner_index": 1, "confidence": 0.95}`}

	got, err := svc.Reconcile(context.Background(), "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if got.ID != winnerObs.ID {
		t.Fatalf("expected winner %s, got %s", winnerObs.ID, got.ID)
	}

	active, err := store.ListActive(context.Background(), "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active) != 1 || active[0].ID != winnerObs.ID {
		t.Fatalf("expected exactly the winner to remain active, got %+v", active)
	}

	var loserRow usermodel.Observation
	for _, o := range store.rows {
		if o.ID == loser.ID {
			loserRow = o
		}
	}
	if !loserRow.Superseded {
		t.Fatalf("expected loser to be marked Superseded, got %+v", loserRow)
	}
	if loserRow.SupersedesID != winnerObs.ID {
		t.Fatalf("expected loser.SupersedesID=%s, got %s", winnerObs.ID, loserRow.SupersedesID)
	}

	// The winning row itself is never mutated by Reconcile.
	var winnerRow usermodel.Observation
	for _, o := range store.rows {
		if o.ID == winnerObs.ID {
			winnerRow = o
		}
	}
	if winnerRow.Superseded || winnerRow.SupersedesID != "" {
		t.Fatalf("winner row must remain untouched, got %+v", winnerRow)
	}
}

func TestUserModelService_Reconcile_NoConflict_IsNoOp(t *testing.T) {
	store := newFakeStore()
	llm := &fakeInference{response: `{"winner_index": 0, "confidence": 1.0}`}
	svc := newTestService(store, llm)

	only, err := svc.Observe(context.Background(), "claude-code", "ws-1", "editor.tabsize",
		usermodel.ObservationPreference, "user prefers 4-space tabs", "message", 0.7)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}

	got, err := svc.Reconcile(context.Background(), "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if got != only {
		t.Fatalf("expected the lone observation back unchanged, got %+v want %+v", got, only)
	}
	if len(llm.calls) != 0 {
		t.Fatalf("Reconcile with a single active observation must not call the judge/LLM, got %d calls", len(llm.calls))
	}

	if store.rows[0].Superseded {
		t.Fatal("a no-op Reconcile must not mark the lone observation superseded")
	}
}

func TestUserModelService_Reconcile_NoActiveObservations_ReturnsError(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	_, err := svc.Reconcile(context.Background(), "ws-1", "nonexistent-topic")
	if err != usermodel.ErrNoObservations {
		t.Fatalf("expected ErrNoObservations, got %v", err)
	}
}

func TestUserModelService_Reconcile_WorkspacesAreIsolatedPartitions(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	// Same topic, different partitions: global (workspaceID="") and "ws-a".
	// These must never be compared against each other by Reconcile.
	global, err := svc.Observe(context.Background(), "claude-code", "", "editor.tabsize",
		usermodel.ObservationPreference, "global default: 2-space tabs", "global default", 0.5)
	if err != nil {
		t.Fatalf("Observe (global): %v", err)
	}
	if _, err := svc.Observe(context.Background(), "claude-code", "ws-a", "editor.tabsize",
		usermodel.ObservationCorrection, "ws-a prefers 4-space tabs", "ws-a correction", 0.9); err != nil {
		t.Fatalf("Observe (ws-a): %v", err)
	}

	llm := &fakeInference{response: `{"winner_index": 0, "confidence": 1.0}`}
	svc.llm = llm

	// Reconciling the global partition must see only the global row (a
	// no-op) even though "ws-a" also has a row for the same topic.
	got, err := svc.Reconcile(context.Background(), "", "editor.tabsize")
	if err != nil {
		t.Fatalf("Reconcile (global): %v", err)
	}
	if got.ID != global.ID {
		t.Fatalf("expected the global observation untouched, got %+v", got)
	}
	if len(llm.calls) != 0 {
		t.Fatalf("cross-partition topics must never reach the judge, got %d calls", len(llm.calls))
	}

	wsActive, err := store.ListActive(context.Background(), "ws-a", "editor.tabsize")
	if err != nil {
		t.Fatalf("ListActive(ws-a): %v", err)
	}
	if len(wsActive) != 1 || wsActive[0].Superseded {
		t.Fatalf("ws-a row must be untouched by reconciling the global partition, got %+v", wsActive)
	}
}
