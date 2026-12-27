package model_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/docsummary/model"
)

const (
	localName = "gemma4:12b-mlx"
	cloudName = "gpt-oss:20b-cloud"
)

// fakeInference records every request. With block set it waits for its context.
type fakeInference struct {
	mu     sync.Mutex
	calls  []inference.CompletionRequest
	answer string
	err    error
	block  bool
}

func (f *fakeInference) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return f.answer, f.err
}

func (f *fakeInference) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeInference) last(t *testing.T) inference.CompletionRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("the inference port got no call")
	}
	return f.calls[len(f.calls)-1]
}

// errPolicy refuses every model with one fixed error.
type errPolicy struct{ err error }

func (p errPolicy) Allow(string) error { return p.err }

func mustRequest(t *testing.T, name string) ds.ModelRequest {
	t.Helper()
	req, err := ds.NewModelRequest(name, "be brief", "summarize this", 256, 0, 7)
	if err != nil {
		t.Fatalf("NewModelRequest: %v", err)
	}
	return req
}

func newModel(t *testing.T, f *fakeInference, allowCloud bool, opts ...model.Option) *model.OllamaSummaryModel {
	t.Helper()
	allOpts := append([]model.Option{model.WithDefaultModel(localName)}, opts...)
	m, err := model.NewOllamaSummaryModel(f, model.NewCloudSuffixPolicy(allowCloud), allOpts...)
	if err != nil {
		t.Fatalf("NewOllamaSummaryModel: %v", err)
	}
	return m
}

func TestConstants(t *testing.T) {
	if model.DefaultModel != "" {
		t.Errorf("DefaultModel = %q, want empty (fail-closed)", model.DefaultModel)
	}
	if model.CallTimeout != 90*time.Second {
		t.Errorf("CallTimeout = %s, want 90s", model.CallTimeout)
	}
}

func TestName_DefaultAndOverride(t *testing.T) {
	f := &fakeInference{}
	if _, err := model.NewOllamaSummaryModel(f, model.NewCloudSuffixPolicy(false)); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("missing default model: err = %v, want ds.ErrInvalid", err)
	}
	if got := newModel(t, f, false).Name(); got != localName {
		t.Errorf("Name() = %q, want %q", got, localName)
	}
	if got := newModel(t, f, false, model.WithDefaultModel("qwen3:8b")).Name(); got != "qwen3:8b" {
		t.Errorf("Name() with WithDefaultModel = %q, want qwen3:8b", got)
	}
}

func TestNewOllamaSummaryModel_RejectsNilPorts(t *testing.T) {
	if _, err := model.NewOllamaSummaryModel(nil, model.NewCloudSuffixPolicy(false)); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("nil inference port: err = %v, want ds.ErrInvalid", err)
	}
	if _, err := model.NewOllamaSummaryModel(&fakeInference{}, nil); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("nil egress policy: err = %v, want ds.ErrInvalid", err)
	}
}

func TestNewOllamaSummaryModel_RejectsBadOptions(t *testing.T) {
	policy := model.NewCloudSuffixPolicy(false)
	if _, err := model.NewOllamaSummaryModel(&fakeInference{}, policy, model.WithTimeout(0)); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("zero timeout: err = %v, want ds.ErrInvalid", err)
	}
	if _, err := model.NewOllamaSummaryModel(&fakeInference{}, policy, model.WithDefaultModel(" ")); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("blank default model: err = %v, want ds.ErrInvalid", err)
	}
	if _, err := model.NewOllamaSummaryModel(&fakeInference{}, policy, model.WithDefaultModel(localName), nil); err != nil {
		t.Errorf("nil option: err = %v, want nil", err)
	}
}

func TestGenerate_ForwardsRequestUnchanged(t *testing.T) {
	f := &fakeInference{answer: "the summary"}
	got, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, localName))
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got != "the summary" {
		t.Errorf("text = %q, want the summary", got)
	}
	if f.count() != 1 {
		t.Fatalf("inference calls = %d, want 1", f.count())
	}
	r := f.last(t)
	if r.Model != localName || r.System != "be brief" || r.Prompt != "summarize this" || r.MaxTokens != 256 {
		t.Errorf("forwarded request = %+v", r)
	}
	if r.Temperature == nil || *r.Temperature != 0 {
		t.Errorf("temperature = %v, want a pointer to 0", r.Temperature)
	}
	if r.Seed == nil || *r.Seed != 7 {
		t.Errorf("seed = %v, want a pointer to 7", r.Seed)
	}
}

func TestGenerate_TimeoutWrapsModelFailed(t *testing.T) {
	f := &fakeInference{block: true}
	m := newModel(t, f, false, model.WithTimeout(20*time.Millisecond))
	_, err := m.Generate(context.Background(), mustRequest(t, localName))
	if !errors.Is(err, ds.ErrModelFailed) {
		t.Fatalf("err = %v, want ds.ErrModelFailed", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the cause context.DeadlineExceeded", err)
	}
	for _, want := range []string{"timed out after 20ms", localName} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	}
}

func TestGenerate_CallerCancelIsNotATimeout(t *testing.T) {
	f := &fakeInference{block: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newModel(t, f, false).Generate(ctx, mustRequest(t, localName))
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want ds.ErrModelFailed and context.Canceled", err)
	}
	if strings.Contains(err.Error(), "timed out") {
		t.Errorf("err = %q, a cancel by the caller must not say timed out", err)
	}
}

func TestGenerate_InferenceErrorKeepsCause(t *testing.T) {
	cause := errors.New("ollama: connection refused")
	f := &fakeInference{err: cause}
	_, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, localName))
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, cause) {
		t.Fatalf("err = %v, want ds.ErrModelFailed and the cause", err)
	}
	if !strings.Contains(err.Error(), localName) {
		t.Errorf("err = %q, want it to name the model", err)
	}
}

func TestGenerate_EmptyAnswerIsError(t *testing.T) {
	for _, answer := range []string{"", " \n\t "} {
		f := &fakeInference{answer: answer}
		_, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, localName))
		if !errors.Is(err, ds.ErrModelFailed) {
			t.Errorf("answer %q: err = %v, want ds.ErrModelFailed", answer, err)
		}
	}
}

func TestGenerate_CloudNameDeniedDoesNotCallInference(t *testing.T) {
	f := &fakeInference{answer: "x"}
	_, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, cloudName))
	if !errors.Is(err, ds.ErrEgressDenied) {
		t.Fatalf("err = %v, want ds.ErrEgressDenied", err)
	}
	if errors.Is(err, ds.ErrModelFailed) {
		t.Errorf("err = %v, a refusal is not a model failure", err)
	}
	if !strings.Contains(err.Error(), cloudName) {
		t.Errorf("err = %q, want it to name the model", err)
	}
	if f.count() != 0 {
		t.Errorf("inference calls = %d, want 0", f.count())
	}
}

func TestGenerate_CloudNameAllowedCallsInference(t *testing.T) {
	f := &fakeInference{answer: "cloud answer"}
	got, err := newModel(t, f, true).Generate(context.Background(), mustRequest(t, cloudName))
	if err != nil || got != "cloud answer" {
		t.Fatalf("Generate = %q, %v", got, err)
	}
	if f.count() != 1 || f.last(t).Model != cloudName {
		t.Errorf("inference calls = %d, model = %q", f.count(), f.last(t).Model)
	}
}

func TestGenerate_LocalNamePassesWithDenyingPolicy(t *testing.T) {
	f := &fakeInference{answer: "ok"}
	if _, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, localName)); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if f.count() != 1 {
		t.Errorf("inference calls = %d, want 1", f.count())
	}
}

func TestGenerate_PolicyErrorKeepsCauseAndModelName(t *testing.T) {
	cause := errors.New("policy store offline")
	f := &fakeInference{answer: "x"}
	m, err := model.NewOllamaSummaryModel(f, errPolicy{err: cause}, model.WithDefaultModel(localName))
	if err != nil {
		t.Fatalf("NewOllamaSummaryModel: %v", err)
	}
	_, err = m.Generate(context.Background(), mustRequest(t, localName))
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), localName) {
		t.Errorf("err = %v, want the cause and the model name", err)
	}
	if f.count() != 0 {
		t.Errorf("inference calls = %d, want 0", f.count())
	}
}

func TestGenerate_NoFallbackAfterError(t *testing.T) {
	f := &fakeInference{err: errors.New("boom")}
	if _, err := newModel(t, f, true).Generate(context.Background(), mustRequest(t, localName)); err == nil {
		t.Fatal("Generate: want an error")
	}
	if f.count() != 1 {
		t.Errorf("inference calls = %d, want exactly 1 (no fallback)", f.count())
	}
}

func TestGenerate_ZeroRequestIsInvalid(t *testing.T) {
	f := &fakeInference{answer: "x"}
	_, err := newModel(t, f, true).Generate(context.Background(), ds.ModelRequest{})
	if !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("err = %v, want ds.ErrInvalid", err)
	}
	if f.count() != 0 {
		t.Errorf("inference calls = %d, want 0", f.count())
	}
}
