package inference

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
)

type fakeInf struct {
	out      string
	err      error
	calls    *int
	gotModel *string
}

func (f fakeInf) Complete(_ context.Context, req domaininference.CompletionRequest) (string, error) {
	if f.calls != nil {
		*f.calls++
	}
	if f.gotModel != nil {
		*f.gotModel = req.Model
	}
	return f.out, f.err
}

func TestFixedModelInference_SetsModelWhenEmpty(t *testing.T) {
	var got string
	f := fixedModelInference{inner: fakeInf{out: "ok", gotModel: &got}, model: "haiku"}
	if _, err := f.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "p"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "haiku" {
		t.Fatalf("expected forced model haiku, got %q", got)
	}
}

func TestFixedModelInference_PreservesExplicitModel(t *testing.T) {
	var got string
	f := fixedModelInference{inner: fakeInf{out: "ok", gotModel: &got}, model: "haiku"}
	if _, err := f.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "p", Model: "sonnet"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "sonnet" {
		t.Fatalf("expected caller model sonnet preserved, got %q", got)
	}
}

func TestFallbackInference_PrimaryOKSkipsSecondary(t *testing.T) {
	var secCalls int
	f := fallbackInference{
		primary:   fakeInf{out: "primary-result"},
		secondary: fakeInf{out: "secondary-result", calls: &secCalls},
	}
	out, err := f.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "p"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if out != "primary-result" {
		t.Fatalf("expected primary-result, got %q", out)
	}
	if secCalls != 0 {
		t.Fatalf("secondary must not be called when primary succeeds, calls=%d", secCalls)
	}
}

func TestFallbackInference_PrimaryErrFallsBack(t *testing.T) {
	var secCalls int
	f := fallbackInference{
		primary:   fakeInf{err: errors.New("ollama down")},
		secondary: fakeInf{out: "haiku-result", calls: &secCalls},
	}
	out, err := f.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "p"})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if out != "haiku-result" {
		t.Fatalf("expected fallback haiku-result, got %q", out)
	}
	if secCalls != 1 {
		t.Fatalf("secondary must be called once on primary error, calls=%d", secCalls)
	}
}

func TestSummaryModel_DefaultAndEnv(t *testing.T) {
	t.Setenv("UKAR_AI_CONFIG_PATH", filepath.Join(t.TempDir(), "absent.yaml"))
	t.Setenv("OLLAMA_SUMMARY_MODEL", "")
	t.Setenv("UKAR_AI_ROLE_SUMMARY_MODEL", "")
	if got := summaryModel(); got != "" {
		t.Fatalf("expected empty fail-closed model when unconfigured, got %q", got)
	}
	t.Setenv("OLLAMA_SUMMARY_MODEL", "custom:1b")
	if got := summaryModel(); got != "custom:1b" {
		t.Fatalf("expected env override custom:1b, got %q", got)
	}
}
