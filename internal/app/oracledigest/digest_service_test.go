package oracledigest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

type fakeLocalInference struct {
	response string
	err      error
	lastReq  inference.CompletionRequest
	called   bool
}

func (f *fakeLocalInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	f.called = true
	f.lastReq = req
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

func TestDigestService_Generate_Success(t *testing.T) {
	fake := &fakeLocalInference{response: "  Resumo denso em um parágrafo.  "}
	svc := NewDigestService(fake)

	got, err := svc.Generate(context.Background(), "Texto original da seção do guide, com detalhes técnicos.")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got != "Resumo denso em um parágrafo." {
		t.Errorf("Generate = %q, want trimmed model output", got)
	}
	if !fake.called {
		t.Fatal("Generate did not call LocalInference.Complete")
	}
	if !strings.Contains(fake.lastReq.System, "NUNCA invente") {
		t.Errorf("system prompt = %q, want it to forbid inventing facts", fake.lastReq.System)
	}
	if fake.lastReq.Prompt == "" {
		t.Error("prompt sent to LocalInference was empty")
	}
}

func TestDigestService_Generate_EmptyInput(t *testing.T) {
	fake := &fakeLocalInference{response: "should never be reached"}
	svc := NewDigestService(fake)

	_, err := svc.Generate(context.Background(), "   ")
	if !errors.Is(err, inference.ErrEmptyInput) {
		t.Fatalf("Generate error = %v, want inference.ErrEmptyInput", err)
	}
	if fake.called {
		t.Error("Generate called LocalInference.Complete with empty input -- should short-circuit")
	}
}

func TestDigestService_Generate_PropagatesInferenceError(t *testing.T) {
	wantErr := errors.New("ollama: connection refused")
	fake := &fakeLocalInference{err: wantErr}
	svc := NewDigestService(fake)

	_, err := svc.Generate(context.Background(), "texto válido")
	if err == nil || !errors.Is(err, wantErr) {
		t.Fatalf("Generate error = %v, want it to wrap %v", err, wantErr)
	}
}

func TestDigestService_Generate_EmptyModelResponse(t *testing.T) {
	fake := &fakeLocalInference{response: "   "}
	svc := NewDigestService(fake)

	_, err := svc.Generate(context.Background(), "texto válido")
	if err == nil {
		t.Fatal("Generate: want error on blank model response, got nil")
	}
}
