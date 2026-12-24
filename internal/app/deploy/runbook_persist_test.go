package depapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// fakeRegistry mimics the runbook engine's versioned upsert.
type fakeRegistry struct {
	byID      map[string]runbook.Runbook
	registers int
}

func (f *fakeRegistry) Show(_ context.Context, _, id string) (runbook.Runbook, error) {
	if r, ok := f.byID[id]; ok {
		return r, nil
	}
	return runbook.Runbook{}, runbook.ErrRunbookNotFound
}

func (f *fakeRegistry) Register(_ context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	f.registers++
	prev, ok := f.byID[r.ID]
	if ok {
		r.Version = prev.Version + 1
	} else {
		r.Version = 1
	}
	r.Active = true // espelha o PgRunbookStore: Register (re)ativa
	if f.byID == nil {
		f.byID = map[string]runbook.Runbook{}
	}
	f.byID[r.ID] = r
	return r, nil
}

// Review Major: runbook desativado + conteúdo idêntico NÃO é no-op — recompilar
// deve re-registrar (e o engine reativa).
func TestCompileAndPersist_ReactivatesDeactivated(t *testing.T) {
	m := fullManifest()
	repo := stubManifests{m: map[string]deploy.Manifest{key(m.Service, m.Env): m}}
	reg := &fakeRegistry{byID: map[string]runbook.Runbook{}}
	uc := NewRunbookCompileUseCase(NewRunbookCompileService(repo, NewGcloudStepRenderer(), nil), reg)
	p := CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "W", RuntimePrefix: "acme-api-"}

	first, err := uc.CompileAndPersist(context.Background(), p, "W", false)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	// desativa fora do fluxo (runbook.deactivate)
	rb := reg.byID[first.RunbookID]
	rb.Active = false
	reg.byID[first.RunbookID] = rb

	second, err := uc.CompileAndPersist(context.Background(), p, "W", false)
	if err != nil {
		t.Fatalf("persist 2: %v", err)
	}
	if !second.Registered || !reg.byID[first.RunbookID].Active {
		t.Fatalf("recompile deve re-registrar/reativar runbook desativado, got registered=%v active=%v", second.Registered, reg.byID[first.RunbookID].Active)
	}
}

func TestCompileAndPersist_NoOpOnSameContent(t *testing.T) {
	m := fullManifest()
	repo := stubManifests{m: map[string]deploy.Manifest{key(m.Service, m.Env): m}}
	reg := &fakeRegistry{byID: map[string]runbook.Runbook{}}
	uc := NewRunbookCompileUseCase(NewRunbookCompileService(repo, NewGcloudStepRenderer(), nil), reg)
	p := CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "acme-api", RuntimePrefix: "acme-api-"}

	first, err := uc.CompileAndPersist(context.Background(), p, "acme-api", false)
	if err != nil {
		t.Fatalf("persist 1: %v", err)
	}
	if !first.Registered || first.Version != 1 {
		t.Fatalf("first compile must register v1, got registered=%v v=%d", first.Registered, first.Version)
	}

	second, err := uc.CompileAndPersist(context.Background(), p, "acme-api", false)
	if err != nil {
		t.Fatalf("persist 2: %v", err)
	}
	if second.Registered || second.Version != 1 || reg.registers != 1 {
		t.Fatalf("unchanged content must be a no-op (keep v1), got registered=%v v=%d registers=%d", second.Registered, second.Version, reg.registers)
	}

	// Manifest change ⇒ content change ⇒ new version.
	m2 := m
	m2.Workload.MaxInstances = 20
	repo.m[key(m.Service, m.Env)] = m2
	third, err := uc.CompileAndPersist(context.Background(), p, "acme-api", false)
	if err != nil {
		t.Fatalf("persist 3: %v", err)
	}
	if !third.Registered || third.Version != 2 {
		t.Fatalf("changed manifest must bump version, got registered=%v v=%d", third.Registered, third.Version)
	}
}

func TestCompileAndPersist_DryRunNeverPersists(t *testing.T) {
	m := fullManifest()
	repo := stubManifests{m: map[string]deploy.Manifest{key(m.Service, m.Env): m}}
	reg := &fakeRegistry{byID: map[string]runbook.Runbook{}}
	uc := NewRunbookCompileUseCase(NewRunbookCompileService(repo, NewGcloudStepRenderer(), nil), reg)

	res, err := uc.CompileAndPersist(context.Background(), CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "W"}, "W", true)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !res.DryRun || res.Registered || reg.registers != 0 {
		t.Fatalf("dry-run must not persist: %+v registers=%d", res, reg.registers)
	}
	if len(res.Runbook.Phases) == 0 {
		t.Fatal("dry-run must still return the rendered runbook")
	}
}

func TestToDeploymentRunbook_Shape(t *testing.T) {
	m := fullManifest()
	svc := newSvc(m)
	c, err := svc.Compile(context.Background(), CompileParams{Service: m.Service, Env: m.Env, WorkspaceID: "W", RuntimePrefix: "acme-api-"})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	r := ToDeploymentRunbook("acme-api", c)
	if r.Type != runbook.TypeDeployment || r.ID != "deploy-core-api-dev" || r.WorkspaceID != "acme-api" {
		t.Fatalf("runbook shape wrong: %+v", r)
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("converted runbook must satisfy the engine's invariants: %v", err)
	}
	for _, s := range r.Steps {
		if s.Target != runbook.TargetLocal {
			t.Fatalf("every step must run under the human's credential (local), got %s", s.Target)
		}
	}
}
