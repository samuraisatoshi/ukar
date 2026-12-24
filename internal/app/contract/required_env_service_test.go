package contract

// required_env_service_test.go — CD-CONTRACT-REQUIRED-ENV: required_env entra
// no hash (mudança = bump; omissão herda; {} explícito limpa com bump) e o
// lookup resolve por owner.

import (
	"context"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

func regReq(re map[string][]string) RegisterRequest {
	return RegisterRequest{
		ContractID: "contracts/api/uploads.md", ContractType: domain.ContractType("rest-api"),
		OwnerWorkspaceID: "acme-api", OwnerDomain: "uploads", VaultPath: "contracts/api/uploads.md",
		Content: "schema v1", DeclaredBump: domain.BumpSeverity("minor"), RequiredEnv: re,
	}
}

func TestRegister_RequiredEnvChangesAreContentChanges(t *testing.T) {
	repo := newFakeRegRepo()
	svc := NewRegistrationService(repo, fixedClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), identityHasher)
	ctx := context.Background()

	// registro inicial com required_env
	res, err := svc.Register(ctx, regReq(map[string][]string{"core-api": {"SENDGRID_API_KEY", "EMAIL_FROM"}}))
	if err != nil || !res.Changed {
		t.Fatalf("registro inicial: changed=%v err=%v", res.Changed, err)
	}
	stored := repo.current["contracts/api/uploads.md"]
	if len(stored.RequiredEnv["core-api"]) != 2 {
		t.Fatalf("required_env não persistido: %+v", stored.RequiredEnv)
	}

	// re-register idêntico → no-op
	res, err = svc.Register(ctx, regReq(map[string][]string{"core-api": {"EMAIL_FROM", "SENDGRID_API_KEY"}})) // ordem diferente, canonicaliza
	if err != nil || res.Changed {
		t.Fatalf("re-register idêntico deve ser no-op: changed=%v err=%v", res.Changed, err)
	}

	// omitir required_env herda (edição rotineira não limpa)
	res, err = svc.Register(ctx, regReq(nil))
	if err != nil || res.Changed {
		t.Fatalf("omitir required_env com mesmo content deve herdar e ser no-op: changed=%v err=%v", res.Changed, err)
	}
	if len(repo.current["contracts/api/uploads.md"].RequiredEnv) == 0 {
		t.Fatal("herdar não pode limpar a declaração")
	}

	// mudar required_env = mudança de conteúdo → bump
	res, err = svc.Register(ctx, regReq(map[string][]string{"core-api": {"SENDGRID_API_KEY"}}))
	if err != nil || !res.Changed {
		t.Fatalf("mudança de required_env deve ser content change: changed=%v err=%v", res.Changed, err)
	}

	// {} explícito limpa — com bump
	res, err = svc.Register(ctx, regReq(map[string][]string{}))
	if err != nil || !res.Changed {
		t.Fatalf("limpar com {} explícito deve ser content change: changed=%v err=%v", res.Changed, err)
	}
	if len(repo.current["contracts/api/uploads.md"].RequiredEnv) != 0 {
		t.Fatalf("declaração deveria ter sido limpa: %+v", repo.current["contracts/api/uploads.md"].RequiredEnv)
	}
}

func TestRequiredEnvFor_ResolvesByOwnerDeduped(t *testing.T) {
	repo := newFakeRegRepo()
	repo.current["c1"] = domain.Contract{ID: "c1", OwnerWorkspaceID: "acme-api",
		RequiredEnv: map[string][]string{"core-api": {"SENDGRID_API_KEY"}}}
	repo.current["c2"] = domain.Contract{ID: "c2", OwnerWorkspaceID: "acme-api",
		RequiredEnv: map[string][]string{"other-svc": {"X"}}}

	svc := NewRequiredEnvService(&ownerListRepo{fakeRegRepo: repo})
	got, err := svc.RequiredEnvFor(context.Background(), []string{"acme-api", "acme-api", ""}, "core-api")
	if err != nil {
		t.Fatalf("RequiredEnvFor: %v", err)
	}
	if len(got) != 1 || len(got["c1"]) != 1 || got["c1"][0] != "SENDGRID_API_KEY" {
		t.Fatalf("got %+v, want só c1→[SENDGRID_API_KEY]", got)
	}
}

// ownerListRepo dá ao fakeRegRepo um ListByOwner de verdade.
type ownerListRepo struct{ *fakeRegRepo }

func (r *ownerListRepo) ListByOwner(_ context.Context, owner string) ([]domain.Contract, error) {
	var out []domain.Contract
	for _, c := range r.current {
		if c.OwnerWorkspaceID == owner {
			out = append(out, c)
		}
	}
	return out, nil
}
