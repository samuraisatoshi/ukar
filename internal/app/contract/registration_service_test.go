package contract

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeRegRepo struct {
	domain.ContractRepository
	current              map[string]domain.Contract
	versions             map[string][]domain.ContractVersionEntry
	saveWithVersionCalls int
	saveCalls            int
	getErr               error
	saveWithVersionErr   error
	saveErr              error
}

func newFakeRegRepo() *fakeRegRepo {
	return &fakeRegRepo{current: map[string]domain.Contract{}, versions: map[string][]domain.ContractVersionEntry{}}
}

func (f *fakeRegRepo) Get(_ context.Context, id string) (domain.Contract, error) {
	if f.getErr != nil {
		return domain.Contract{}, f.getErr
	}
	c, ok := f.current[id]
	if !ok {
		return domain.Contract{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeRegRepo) Save(_ context.Context, c domain.Contract) error {
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	f.current[c.ID] = c
	return nil
}

func (f *fakeRegRepo) SaveWithVersion(_ context.Context, c domain.Contract, e domain.ContractVersionEntry) error {
	f.saveWithVersionCalls++
	if f.saveWithVersionErr != nil {
		return f.saveWithVersionErr
	}
	for _, existing := range f.versions[c.ID] {
		if existing.Version == e.Version {
			if existing.ContentHash != e.ContentHash {
				return domain.ErrVersionHashMismatch
			}
			f.current[c.ID] = c
			return nil // idempotent no-op on the history side
		}
	}
	f.current[c.ID] = c
	f.versions[c.ID] = append(f.versions[c.ID], e)
	return nil
}

func fixedClock(t time.Time) func() time.Time { return func() time.Time { return t } }

func identityHasher(s string) string { return s } // deterministic stub — content itself is the "hash"

func TestRegistrationService_Register_NewContract(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)

	result, err := svc.Register(context.Background(), RegisterRequest{
		ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api",
		VaultPath: "contracts/c1.md", Content: "v1 body", LinkedSymbolFQN: "pkg.Foo",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !result.Changed {
		t.Fatal("Changed = false, want true for a brand-new contract")
	}
	if result.NewVersion != domain.FirstSemVer {
		t.Fatalf("NewVersion = %v, want FirstSemVer", result.NewVersion)
	}
	if len(repo.versions["c1"]) != 1 {
		t.Fatalf("versions recorded = %d, want 1", len(repo.versions["c1"]))
	}
	if repo.current["c1"].LinkedSymbolFQN != "pkg.Foo" {
		t.Fatalf("LinkedSymbolFQN = %q, want pkg.Foo (must be applied on creation)", repo.current["c1"].LinkedSymbolFQN)
	}
}

func TestRegistrationService_Register_NewContract_PropagatesDomainValidation(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)

	_, err := svc.Register(context.Background(), RegisterRequest{
		ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "", // empty owner
		VaultPath: "contracts/c1.md", Content: "v1 body",
	})
	if !errors.Is(err, domain.ErrEmptyOwnerWorkspaceID) {
		t.Fatalf("error = %v, want ErrEmptyOwnerWorkspaceID", err)
	}
	if repo.saveWithVersionCalls != 0 {
		t.Fatalf("SaveWithVersion calls = %d, want 0 (invalid contract must not be persisted)", repo.saveWithVersionCalls)
	}
}

func TestRegistrationService_Register_EmptyContentRejected(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)

	_, err := svc.Register(context.Background(), RegisterRequest{
		ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api",
		VaultPath: "contracts/c1.md", Content: "",
	})
	if !errors.Is(err, domain.ErrEmptyContent) {
		t.Fatalf("error = %v, want ErrEmptyContent", err)
	}
}

func TestRegistrationService_Register_SameContentIsNoOp(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	req := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "same body"}
	if _, err := svc.Register(ctx, req); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}
	callsAfterInitial := repo.saveWithVersionCalls

	result, err := svc.Register(ctx, req) // identical content again
	if err != nil {
		t.Fatalf("Register (repeat): %v", err)
	}
	if result.Changed {
		t.Fatal("Changed = true, want false (identical content_hash must be a no-op)")
	}
	if len(repo.versions["c1"]) != 1 {
		t.Fatalf("versions recorded = %d, want 1 (no extra history entry on no-op)", len(repo.versions["c1"]))
	}
	// The real invariant: no-op must not touch SaveWithVersion at all, not just
	// "not add a duplicate version" (a fake that dedupes internally could pass
	// the versions-count assertion above while still writing every time).
	if repo.saveWithVersionCalls != callsAfterInitial {
		t.Fatalf("SaveWithVersion calls = %d, want %d (true no-op must not write)", repo.saveWithVersionCalls, callsAfterInitial)
	}
}

func TestRegistrationService_Register_NoOpStillAppliesMetadata(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	req := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "same body"}
	if _, err := svc.Register(ctx, req); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}

	withSymbol := req
	withSymbol.LinkedSymbolFQN = "pkg.Bar"
	withSymbol.VaultPath = "contracts/c1-moved.md"
	result, err := svc.Register(ctx, withSymbol)
	if err != nil {
		t.Fatalf("Register (metadata-only): %v", err)
	}
	if result.Changed {
		t.Fatal("Changed = true, want false (metadata-only is not a version change)")
	}
	if repo.saveCalls != 1 {
		t.Fatalf("Save calls = %d, want 1 (metadata delta must persist via Save, not SaveWithVersion)", repo.saveCalls)
	}
	if repo.current["c1"].LinkedSymbolFQN != "pkg.Bar" || repo.current["c1"].VaultPath != "contracts/c1-moved.md" {
		t.Fatalf("metadata not applied: %+v", repo.current["c1"])
	}
	if len(repo.versions["c1"]) != 1 {
		t.Fatalf("versions recorded = %d, want 1 (metadata-only must not add history)", len(repo.versions["c1"]))
	}
}

func TestRegistrationService_Register_ContentChangeBumpsVersion(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	base := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "v1 body"}
	if _, err := svc.Register(ctx, base); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}

	cases := []struct {
		name    string
		sev     domain.BumpSeverity
		want    domain.SemVer
		content string
	}{
		{"patch", domain.BumpPatch, domain.SemVer{Major: 1, Minor: 0, Patch: 1}, "v1.0.1 body"},
		{"minor", domain.BumpMinor, domain.SemVer{Major: 1, Minor: 1, Patch: 0}, "v1.1.0 body"},
		{"major", domain.BumpMajor, domain.SemVer{Major: 2, Minor: 0, Patch: 0}, "v2.0.0 body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			req.Content = tc.content
			req.DeclaredBump = tc.sev
			req.Breaking = tc.sev == domain.BumpMajor
			result, err := svc.Register(ctx, req)
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			if !result.Changed {
				t.Fatal("Changed = false, want true")
			}
			if result.NewVersion != tc.want {
				t.Fatalf("NewVersion = %v, want %v", result.NewVersion, tc.want)
			}
			wantBreaking := tc.sev == domain.BumpMajor
			if result.Breaking != wantBreaking {
				t.Fatalf("Breaking = %v, want %v", result.Breaking, wantBreaking)
			}
		})
	}
	if len(repo.versions["c1"]) != 4 { // 1 initial + 3 bumps
		t.Fatalf("versions recorded = %d, want 4", len(repo.versions["c1"]))
	}
}

func TestRegistrationService_Register_InvalidDeclaredBump(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	base := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "v1 body"}
	if _, err := svc.Register(ctx, base); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}

	changed := base
	changed.Content = "v2 body"
	changed.DeclaredBump = "nonsense"
	_, err := svc.Register(ctx, changed)
	if !errors.Is(err, domain.ErrInvalidBumpSeverity) {
		t.Fatalf("error = %v, want ErrInvalidBumpSeverity", err)
	}
}

func TestRegistrationService_Register_NonOwnerCannotChange(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	base := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "v1 body"}
	if _, err := svc.Register(ctx, base); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}
	callsAfterInitial := repo.saveWithVersionCalls

	hijack := base
	hijack.OwnerWorkspaceID = "OTHER-WORKSPACE"
	hijack.Content = "hijacked body"
	hijack.DeclaredBump = domain.BumpPatch
	_, err := svc.Register(ctx, hijack)
	if !errors.Is(err, domain.ErrNotContractOwner) {
		t.Fatalf("error = %v, want ErrNotContractOwner", err)
	}
	if repo.saveWithVersionCalls != callsAfterInitial {
		t.Fatalf("SaveWithVersion calls = %d, want %d (non-owner write must not persist)", repo.saveWithVersionCalls, callsAfterInitial)
	}
}

// Regression for CD-CONTRACT-DOMAIN-REF: OwnerDomain is a correctable label
// under the SAME owner workspace, not a second ownership gate — a domain
// mismatch alone (same workspace) must backfill/correct the domain, never
// reject as ErrNotContractOwner.
func TestRegistrationService_Register_SameWorkspaceDifferentDomain_CorrectsDomain(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	base := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "", VaultPath: "contracts/c1.md", Content: "v1 body"}
	// A contract registered before OwnerDomain existed lands with empty domain
	// via NewContract validation... so seed it directly in the fake to model
	// that legacy state without going through Register (which would reject
	// empty OwnerDomain on a brand-new contract, correctly).
	legacy, err := domain.NewContract("c1", domain.ContractTypeRESTAPI, "acme-api", "legacy-unset", "contracts/c1.md", "v1 body", now)
	if err != nil {
		t.Fatalf("seed NewContract: %v", err)
	}
	repo.current["c1"] = legacy
	repo.versions["c1"] = []domain.ContractVersionEntry{{ContractID: "c1", Version: legacy.Version, ContentHash: legacy.ContentHash, CreatedAt: now}}

	correction := base
	correction.OwnerDomain = "orders-api"
	result, err := svc.Register(ctx, correction)
	if err != nil {
		t.Fatalf("Register (domain correction): %v", err)
	}
	if result.Changed {
		t.Fatal("Changed = true, want false (domain correction alone is metadata, not a version change)")
	}
	if repo.current["c1"].OwnerDomain != "orders-api" {
		t.Fatalf("OwnerDomain = %q, want orders-api (backfill must apply)", repo.current["c1"].OwnerDomain)
	}
}

func TestRegistrationService_Register_PropagatesGetError(t *testing.T) {
	repo := newFakeRegRepo()
	repo.getErr = errors.New("boom: connection reset")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)

	_, err := svc.Register(context.Background(), RegisterRequest{
		ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api",
		VaultPath: "contracts/c1.md", Content: "v1 body",
	})
	if err == nil || err.Error() != "boom: connection reset" {
		t.Fatalf("error = %v, want the raw Get error propagated", err)
	}
}

func TestRegistrationService_Register_PropagatesSaveWithVersionError(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)

	repo.saveWithVersionErr = errors.New("boom: disk full")
	_, err := svc.Register(context.Background(), RegisterRequest{
		ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api",
		VaultPath: "contracts/c1.md", Content: "v1 body",
	})
	if err == nil || err.Error() != "boom: disk full" {
		t.Fatalf("error = %v, want the raw SaveWithVersion error propagated", err)
	}
}

func TestRegistrationService_Register_SurfacesVersionHashMismatch(t *testing.T) {
	repo := newFakeRegRepo()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := NewRegistrationService(repo, fixedClock(now), identityHasher)
	ctx := context.Background()

	base := RegisterRequest{ContractID: "c1", ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", VaultPath: "contracts/c1.md", Content: "v1 body"}
	if _, err := svc.Register(ctx, base); err != nil {
		t.Fatalf("Register (initial): %v", err)
	}
	// Pre-seed the fake so the NEXT patch bump collides on an already-recorded
	// version with a different hash — simulates the repo-level detection that
	// a real Postgres SaveWithVersion would surface (CD-CONTRACT-A3).
	repo.versions["c1"] = append(repo.versions["c1"], domain.ContractVersionEntry{
		ContractID: "c1", Version: domain.SemVer{Major: 1, Minor: 0, Patch: 1}, ContentHash: "someone-elses-content",
	})

	changed := base
	changed.Content = "v1.0.1 body"
	changed.DeclaredBump = domain.BumpPatch
	_, err := svc.Register(ctx, changed)
	if !errors.Is(err, domain.ErrVersionHashMismatch) {
		t.Fatalf("error = %v, want ErrVersionHashMismatch", err)
	}
}
