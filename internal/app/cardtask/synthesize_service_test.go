package cardtask

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// fakeRepo is an in-memory domain.CardTaskRepository scoped to a single card,
// enough to exercise SynthesizeService/IntegrateService without Postgres.
type fakeRepo struct {
	tasks        []domain.CardTask
	allValidated bool
}

func (f *fakeRepo) Save(context.Context, domain.CardTask) error { return nil }

func (f *fakeRepo) Update(_ context.Context, t domain.CardTask) error {
	for i := range f.tasks {
		if f.tasks[i].ID == t.ID {
			f.tasks[i] = t
			return nil
		}
	}
	return domain.ErrNotFound
}

func (f *fakeRepo) Get(_ context.Context, taskID string) (domain.CardTask, error) {
	for _, t := range f.tasks {
		if t.ID == taskID {
			return t, nil
		}
	}
	return domain.CardTask{}, domain.ErrNotFound
}

func (f *fakeRepo) ListByCard(_ context.Context, cardID string) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.tasks {
		if t.CardID == cardID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListByStatus(_ context.Context, status domain.TaskStatus) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.tasks {
		if t.Status == status {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeRepo) Delete(context.Context, string) error { return nil }

func (f *fakeRepo) AllValidated(context.Context, string) (bool, error) { return f.allValidated, nil }

func validatedTask(id, cardID, report string) domain.CardTask {
	return domain.CardTask{
		ID: id, CardID: cardID,
		Contract:         domain.TaskContract{CardID: cardID, CardSummary: "resumo", Unit: domain.Unit{Type: domain.UnitClass, Name: "x"}},
		Status:           domain.StatusValidated,
		ValidationReport: report,
	}
}

// fakeLLM scripts LocalInference.Complete for the synthesis prompt.
type fakeLLM struct {
	resp string
	err  error
}

func (f fakeLLM) Complete(context.Context, inference.CompletionRequest) (string, error) {
	return f.resp, f.err
}

func TestSynthesize_NotAllValidatedPropagatesError(t *testing.T) {
	repo := &fakeRepo{allValidated: false}
	sv := NewSynthesizeService(repo, fakeLLM{})
	_, err := sv.Synthesize(context.Background(), "CARD-1")
	if !errors.Is(err, domain.ErrNotAllValidated) {
		t.Fatalf("want ErrNotAllValidated, got %v", err)
	}
}

func TestSynthesize_NeverSkipsAnyReportInThePrompt(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{
		validatedTask("T1", "CARD-1", "marker-alpha"),
		validatedTask("T2", "CARD-1", "marker-beta"),
		validatedTask("T3", "CARD-1", "marker-gamma"),
	}}
	var capturedPrompt string
	llm := fakeLLMFunc(func(_ context.Context, req inference.CompletionRequest) (string, error) {
		capturedPrompt = req.Prompt
		return "RESUMO:\nok\n\nCONFLITOS:\nnenhum", nil
	})
	sv := NewSynthesizeService(repo, llm)
	brief, err := sv.Synthesize(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	for _, marker := range []string{"marker-alpha", "marker-beta", "marker-gamma"} {
		if !contains(capturedPrompt, marker) {
			t.Errorf("prompt missing %q — a report was silently dropped: %s", marker, capturedPrompt)
		}
	}
	if brief.TaskCount != 3 || !brief.ReadyToIntegrate {
		t.Errorf("unexpected brief: %+v", brief)
	}
}

func TestSynthesize_DetectsConflicts(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{
		validatedTask("T1", "CARD-1", "report 1"),
		validatedTask("T2", "CARD-1", "report 2"),
	}}
	llm := fakeLLM{resp: "RESUMO:\nEntregou X e Y.\n\nCONFLITOS:\nT2: sobrescreve arquivo alterado por T1"}
	sv := NewSynthesizeService(repo, llm)
	brief, err := sv.Synthesize(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if brief.ReadyToIntegrate {
		t.Fatal("expected ReadyToIntegrate=false when a conflict is reported")
	}
	if len(brief.Conflicts) != 1 || brief.Conflicts[0].TaskID != "T2" {
		t.Errorf("unexpected conflicts: %+v", brief.Conflicts)
	}
}

func TestSynthesize_NilLLMFailsOpenReady(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{validatedTask("T1", "CARD-1", "report")}}
	sv := NewSynthesizeService(repo, nil)
	brief, err := sv.Synthesize(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if !brief.ReadyToIntegrate {
		t.Error("nil LLM must fail open (ReadyToIntegrate=true), never block")
	}
}

func TestSynthesize_LLMErrorFailsOpenReady(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{validatedTask("T1", "CARD-1", "report")}}
	sv := NewSynthesizeService(repo, fakeLLM{err: errors.New("ollama unreachable")})
	brief, err := sv.Synthesize(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if !brief.ReadyToIntegrate {
		t.Error("LLM failure must fail open (ReadyToIntegrate=true), never block")
	}
}

func TestIntegrate_WithSynthesisBlocksOnConflicts(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{
		validatedTask("T1", "CARD-1", "report 1"),
		validatedTask("T2", "CARD-1", "report 2"),
	}}
	llm := fakeLLM{resp: "RESUMO:\nok\n\nCONFLITOS:\nT2: sobrescreve arquivo alterado por T1"}
	integrate := NewIntegrateService(repo).WithSynthesis(NewSynthesizeService(repo, llm))

	_, err := integrate.Integrate(context.Background(), "CARD-1")
	if !errors.Is(err, domain.ErrConflictsUnresolved) {
		t.Fatalf("regression: Integrate did not block on unresolved conflict, err=%v", err)
	}
	for _, task := range repo.tasks {
		if task.Status != domain.StatusValidated {
			t.Errorf("regression: task %s transitioned to %s despite a conflicting synthesis", task.ID, task.Status)
		}
	}
}

func TestIntegrate_FailOpenWhenLLMUnavailable(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{validatedTask("T1", "CARD-1", "report")}}
	llm := fakeLLM{err: errors.New("ollama unreachable")}
	integrate := NewIntegrateService(repo).WithSynthesis(NewSynthesizeService(repo, llm))

	result, err := integrate.Integrate(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Integrate must fail open when LLM is unavailable, got err=%v", err)
	}
	if result.TaskCount != 1 {
		t.Errorf("want 1 task integrated, got %d", result.TaskCount)
	}
	if repo.tasks[0].Status != domain.StatusIntegrated {
		t.Errorf("want task integrated, got status=%s", repo.tasks[0].Status)
	}
}

func TestIntegrate_WithoutSynthesisBehavesUkaraseline(t *testing.T) {
	repo := &fakeRepo{allValidated: true, tasks: []domain.CardTask{validatedTask("T1", "CARD-1", "report")}}
	integrate := NewIntegrateService(repo)

	result, err := integrate.Integrate(context.Background(), "CARD-1")
	if err != nil {
		t.Fatalf("Integrate: %v", err)
	}
	if result.Brief != nil {
		t.Errorf("want no Brief when WithSynthesis was never called, got %+v", result.Brief)
	}
	if result.IntegratedAt.IsZero() || result.IntegratedAt.After(time.Now()) {
		t.Errorf("unexpected IntegratedAt: %v", result.IntegratedAt)
	}
}

func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

type fakeLLMFunc func(context.Context, inference.CompletionRequest) (string, error)

func (f fakeLLMFunc) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	return f(ctx, req)
}
