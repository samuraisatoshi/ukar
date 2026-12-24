package icg_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ─── in-memory fake ───────────────────────────────────────────────────────────

type fakePolicyStore struct {
	policies map[string]icg.Policy
}

func newFakePolicyStore() *fakePolicyStore {
	return &fakePolicyStore{policies: map[string]icg.Policy{}}
}

func (f *fakePolicyStore) AddPolicy(_ context.Context, p icg.Policy) error {
	if _, exists := f.policies[p.ID]; exists {
		return icg.ErrDuplicatePolicy
	}
	f.policies[p.ID] = p
	return nil
}

func (f *fakePolicyStore) GetPolicy(_ context.Context, id string) (icg.Policy, error) {
	p, ok := f.policies[id]
	if !ok {
		return icg.Policy{}, icg.ErrPolicyNotFound
	}
	return p, nil
}

func (f *fakePolicyStore) ListPolicies(_ context.Context, domain icg.PolicyDomain, severity icg.PolicySeverity, activeOnly bool) ([]icg.Policy, error) {
	var out []icg.Policy
	for _, p := range f.policies {
		if activeOnly && !p.Active {
			continue
		}
		if domain != "" && p.Domain != domain {
			continue
		}
		if severity != "" && p.Severity != severity {
			continue
		}
		out = append(out, p)
	}
	if out == nil {
		out = []icg.Policy{}
	}
	return out, nil
}

func (f *fakePolicyStore) DeactivatePolicy(_ context.Context, id string) error {
	p, ok := f.policies[id]
	if !ok {
		return icg.ErrPolicyNotFound
	}
	p.Active = false
	f.policies[id] = p
	return nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func mustRule(t *testing.T, m map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal rule: %v", err)
	}
	return b
}

func samplePolicy(t *testing.T, id string) icg.Policy {
	t.Helper()
	return icg.Policy{
		ID:       id,
		Domain:   icg.DomainIAM,
		Severity: icg.SeverityViolation,
		Rule:     mustRule(t, map[string]any{"for_type": "service", "condition": "true", "message": "test"}),
		Active:   true,
	}
}

// ─── AddPolicy ────────────────────────────────────────────────────────────────

func TestFakePolicyStore_AddPolicy(t *testing.T) {
	store := newFakePolicyStore()
	ctx := context.Background()

	p := samplePolicy(t, "p1")
	if err := store.AddPolicy(ctx, p); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := store.AddPolicy(ctx, p); err != icg.ErrDuplicatePolicy {
		t.Fatalf("expected ErrDuplicatePolicy, got: %v", err)
	}
}

// ─── ListPolicies ─────────────────────────────────────────────────────────────

func TestFakePolicyStore_ListPolicies(t *testing.T) {
	store := newFakePolicyStore()
	ctx := context.Background()

	p1 := samplePolicy(t, "p1")
	p2 := samplePolicy(t, "p2")
	p2.Domain = icg.DomainNetworking

	_ = store.AddPolicy(ctx, p1)
	_ = store.AddPolicy(ctx, p2)

	all, _ := store.ListPolicies(ctx, "", "", true)
	if len(all) != 2 {
		t.Fatalf("expected 2 policies, got %d", len(all))
	}

	iamOnly, _ := store.ListPolicies(ctx, icg.DomainIAM, "", true)
	if len(iamOnly) != 1 {
		t.Fatalf("expected 1 IAM policy, got %d", len(iamOnly))
	}
}

// ─── DeactivatePolicy ─────────────────────────────────────────────────────────

func TestFakePolicyStore_DeactivatePolicy(t *testing.T) {
	store := newFakePolicyStore()
	ctx := context.Background()

	p := samplePolicy(t, "p1")
	_ = store.AddPolicy(ctx, p)

	if err := store.DeactivatePolicy(ctx, "p1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, _ := store.GetPolicy(ctx, "p1")
	if got.Active {
		t.Fatal("expected policy to be inactive after DeactivatePolicy")
	}

	if err := store.DeactivatePolicy(ctx, "unknown"); err != icg.ErrPolicyNotFound {
		t.Fatalf("expected ErrPolicyNotFound, got: %v", err)
	}
}
