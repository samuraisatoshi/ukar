package agentregistry_test

import (
	"context"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeClock struct{ t time.Time }

func (c fakeClock) Now() time.Time { return c.t }

var testClock = fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}

type fakeProfileRepo struct {
	store          map[domain.AgentProfileID]domain.AgentProfile
	findByCapCalls []string
	// rejectNextSaveConditional forces the next SaveConditional call to
	// report a CAS failure (false, nil), regardless of expectedUpdatedAt —
	// used to test the app layer's handling of a repo-level rejection
	// without needing a real concurrent writer.
	rejectNextSaveConditional bool
}

func newFakeProfileRepo() *fakeProfileRepo {
	return &fakeProfileRepo{store: make(map[domain.AgentProfileID]domain.AgentProfile)}
}

func (r *fakeProfileRepo) Save(_ context.Context, p domain.AgentProfile) error {
	if p.BuiltIn {
		existing, ok := r.store[p.ID]
		if ok && existing.BuiltIn {
			return nil // simulate ON CONFLICT guard — skip update for built_in
		}
	}
	r.store[p.ID] = p
	return nil
}

// SaveConditional mirrors PgAgentProfileRepo's CAS semantics: a brand new ID
// always saves (no existing row to conflict with); an existing row only
// saves when its stored UpdatedAt still matches expectedUpdatedAt.
func (r *fakeProfileRepo) SaveConditional(_ context.Context, p domain.AgentProfile, expectedUpdatedAt time.Time) (bool, error) {
	if r.rejectNextSaveConditional {
		r.rejectNextSaveConditional = false
		return false, nil
	}
	existing, ok := r.store[p.ID]
	if !ok {
		r.store[p.ID] = p
		return true, nil
	}
	if existing.BuiltIn {
		return false, nil
	}
	if !existing.UpdatedAt.Equal(expectedUpdatedAt) {
		return false, nil
	}
	r.store[p.ID] = p
	return true, nil
}

func (r *fakeProfileRepo) FindByID(_ context.Context, id domain.AgentProfileID) (domain.AgentProfile, error) {
	p, ok := r.store[id]
	if !ok {
		return domain.AgentProfile{}, domain.ErrProfileNotFound
	}
	return p, nil
}

func (r *fakeProfileRepo) FindByCapability(_ context.Context, cap string) ([]domain.AgentProfile, error) {
	r.findByCapCalls = append(r.findByCapCalls, cap)
	var out []domain.AgentProfile
	for _, p := range r.store {
		for _, c := range p.Capabilities {
			if c == cap {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

func (r *fakeProfileRepo) FindByStatus(_ context.Context, s domain.AgentStatus) ([]domain.AgentProfile, error) {
	var out []domain.AgentProfile
	for _, p := range r.store {
		if p.Status == s {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *fakeProfileRepo) FindAll(_ context.Context) ([]domain.AgentProfile, error) {
	out := make([]domain.AgentProfile, 0, len(r.store))
	for _, p := range r.store {
		out = append(out, p)
	}
	return out, nil
}

func (r *fakeProfileRepo) Delete(_ context.Context, id domain.AgentProfileID) error {
	delete(r.store, id)
	return nil
}

func (r *fakeProfileRepo) Exists(_ context.Context, id domain.AgentProfileID) (bool, error) {
	_, ok := r.store[id]
	return ok, nil
}

type fakeAuditRepo struct {
	entries []domain.AuditEntry
}

func (a *fakeAuditRepo) Append(_ context.Context, e domain.AuditEntry) error {
	a.entries = append(a.entries, e)
	return nil
}

func (a *fakeAuditRepo) ListByAgent(_ context.Context, _ domain.AgentProfileID, _ int) ([]domain.AuditEntry, error) {
	return nil, nil
}

func (a *fakeAuditRepo) ListByEvent(_ context.Context, _ string, _ int) ([]domain.AuditEntry, error) {
	return nil, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func newService() (*appregistry.AgentRegistryService, *fakeProfileRepo, *fakeAuditRepo) {
	profiles := newFakeProfileRepo()
	audit := &fakeAuditRepo{}
	svc := appregistry.NewAgentRegistryService(profiles, audit, testClock)
	return svc, profiles, audit
}

func validProfile(id string) domain.AgentProfile {
	return domain.AgentProfile{
		ID:     domain.AgentProfileID(id),
		Role:   domain.RoleSpecialist,
		Status: domain.StatusDraft,
	}
}
