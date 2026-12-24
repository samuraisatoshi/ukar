package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// synthFakeRepo is a minimal in-memory domain.CardTaskRepository, local to
// this test file to avoid coupling to internal/app/cardtask's own fakes.
type synthFakeRepo struct {
	tasks        []domain.CardTask
	allValidated bool
}

func (f *synthFakeRepo) Save(context.Context, domain.CardTask) error { return nil }
func (f *synthFakeRepo) Update(_ context.Context, t domain.CardTask) error {
	for i := range f.tasks {
		if f.tasks[i].ID == t.ID {
			f.tasks[i] = t
			return nil
		}
	}
	return domain.ErrNotFound
}
func (f *synthFakeRepo) Get(_ context.Context, taskID string) (domain.CardTask, error) {
	for _, t := range f.tasks {
		if t.ID == taskID {
			return t, nil
		}
	}
	return domain.CardTask{}, domain.ErrNotFound
}
func (f *synthFakeRepo) ListByCard(_ context.Context, cardID string) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.tasks {
		if t.CardID == cardID {
			out = append(out, t)
		}
	}
	return out, nil
}
func (f *synthFakeRepo) ListByStatus(_ context.Context, status domain.TaskStatus) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.tasks {
		if t.Status == status {
			out = append(out, t)
		}
	}
	return out, nil
}
func (f *synthFakeRepo) Delete(context.Context, string) error { return nil }
func (f *synthFakeRepo) AllValidated(context.Context, string) (bool, error) {
	return f.allValidated, nil
}

type synthFakeLLM struct{ resp string }

func (f synthFakeLLM) Complete(context.Context, inference.CompletionRequest) (string, error) {
	return f.resp, nil
}

func noCardsFactory(string) kanban.CardReader { return nil }

func TestHandleSynthesize_NotConfiguredReturns501(t *testing.T) {
	h := NewCardTaskValidateHandlers(noCardsFactory, func(string) domain.CardTaskRepository { return &synthFakeRepo{} })
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/cardtask.synthesize", bytes.NewReader([]byte(`{"card_id":"CARD-1"}`)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("want 501 when synthesis not configured, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleSynthesize_HappyPath(t *testing.T) {
	repo := &synthFakeRepo{allValidated: true, tasks: []domain.CardTask{
		{ID: "T1", CardID: "CARD-1", Status: domain.StatusValidated, ValidationReport: "tudo ok"},
	}}
	repoFor := func(string) domain.CardTaskRepository { return repo }
	h := NewCardTaskValidateHandlers(noCardsFactory, repoFor).
		WithSynthesis(func(string) *ctapp.SynthesizeService {
			return ctapp.NewSynthesizeService(repo, synthFakeLLM{resp: "RESUMO:\nEntregou tudo.\n\nCONFLITOS:\nnenhum"})
		})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/cardtask.synthesize", bytes.NewReader([]byte(`{"card_id":"CARD-1"}`)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var brief domain.IntegrationBrief
	if err := json.Unmarshal(rec.Body.Bytes(), &brief); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !brief.ReadyToIntegrate || brief.TaskCount != 1 {
		t.Errorf("unexpected brief: %+v", brief)
	}
}

func TestHandleIntegrate_BlocksWithConflictsFrom409(t *testing.T) {
	repo := &synthFakeRepo{allValidated: true, tasks: []domain.CardTask{
		{ID: "T1", CardID: "CARD-1", Status: domain.StatusValidated, ValidationReport: "report 1"},
		{ID: "T2", CardID: "CARD-1", Status: domain.StatusValidated, ValidationReport: "report 2"},
	}}
	repoFor := func(string) domain.CardTaskRepository { return repo }
	h := NewCardTaskValidateHandlers(noCardsFactory, repoFor).
		WithSynthesis(func(string) *ctapp.SynthesizeService {
			return ctapp.NewSynthesizeService(repo, synthFakeLLM{resp: "RESUMO:\nok\n\nCONFLITOS:\nT2: sobrescreve arquivo alterado por T1"})
		})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest("POST", "/tools/cardtask.integrate", bytes.NewReader([]byte(`{"card_id":"CARD-1"}`)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("want 409 on unresolved conflicts, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, task := range repo.tasks {
		if task.Status != domain.StatusValidated {
			t.Errorf("regression: task %s transitioned despite conflicting synthesis", task.ID)
		}
	}
}
