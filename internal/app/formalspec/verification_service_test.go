package formalspec

import (
	"context"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

type fakeHasher struct {
	commit string
	hashes map[string]string
}

func (h *fakeHasher) HeadCommit(context.Context) (string, error) { return h.commit, nil }
func (h *fakeHasher) HashFile(_ context.Context, rel string) (string, error) {
	return h.hashes[rel], nil
}

type memStore struct {
	specs map[string]domain.VerificationSpec
}

func (m *memStore) Save(_ context.Context, s domain.VerificationSpec) error {
	m.specs[s.ID] = s
	return nil
}

func (m *memStore) Load(_ context.Context, id string) (domain.VerificationSpec, error) {
	return m.specs[id], nil
}

func (m *memStore) ListByCard(_ context.Context, cardID string) ([]domain.VerificationSpec, error) {
	var out []domain.VerificationSpec
	for _, s := range m.specs {
		if s.CardID == cardID {
			out = append(out, s)
		}
	}
	return out, nil
}

type fakeRecorder struct {
	count int
}

func (r *fakeRecorder) RecordVerificationDrift(context.Context, string, domain.DriftReport) error {
	r.count++
	return nil
}

func TestVerificationService_ScaffoldAndDriftRecording(t *testing.T) {
	ctx := context.Background()
	hasher := &fakeHasher{commit: "c1", hashes: map[string]string{"a.go": "h1"}}
	store := &memStore{specs: make(map[string]domain.VerificationSpec)}
	rec := &fakeRecorder{}
	svc := NewVerificationService(hasher, store, rec)

	spec, stub, err := svc.Scaffold(ctx, ScaffoldRequest{
		ID:           "vs-card",
		CardID:       "CD-SWARM-14",
		Title:        "Card Drift",
		CoveredFiles: []string{"a.go"},
		Invariants:   []string{"inv_a"},
		Persist:      true,
	})
	if err != nil || stub == "" || spec.SyncCommit != "c1" {
		t.Fatalf("Scaffold: spec=%+v err=%v", spec, err)
	}
	// Mark mutation caught so only file change drives drift later.
	spec.Mutations[0].Caught = true
	_ = store.Save(ctx, spec)

	clean, err := svc.CheckDrift(ctx, "ws-1", "vs-card")
	if err != nil || clean.HasDrift || rec.count != 0 {
		t.Fatalf("expected clean check, got %+v rec=%d err=%v", clean, rec.count, err)
	}

	hasher.commit = "c2"
	hasher.hashes["a.go"] = "h2"
	drifted, err := svc.CheckDrift(ctx, "ws-1", "vs-card")
	if err != nil || !drifted.HasDrift || rec.count != 1 {
		t.Fatalf("expected drift recorded once, got %+v rec=%d err=%v", drifted, rec.count, err)
	}
}
