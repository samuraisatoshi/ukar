package inference_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// fakeClaudeOnPath creates a fake "claude" executable in a temp dir and
// prepends it to PATH for the duration of the test, so claudecli.Available()
// (exec.LookPath("claude")) reports true without depending on the real CLI
// being installed in the test environment.
func fakeClaudeOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// noPathAtAll clears PATH so claudecli.Available() reliably reports false,
// regardless of whether a real claude CLI happens to be installed on the host
// running this test.
func noPathAtAll(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", "")
}

func TestSelectCompleter_OllamaConfigured(t *testing.T) {
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("MAGNITUDE_URL", "")
	t.Setenv("OLLAMA_URL", "http://localhost:11434")
	got := infrainference.SelectCompleter()
	if _, ok := got.(*ollamainfra.OllamaLocalInference); !ok {
		t.Fatalf("SelectCompleter() = %T, want *ollama.OllamaLocalInference", got)
	}
}

func TestSelectCompleter_MagnitudeExplicitAndAuto(t *testing.T) {
	t.Setenv("OLLAMA_URL", "http://localhost:11434")
	t.Setenv("UKAR_AI_PROVIDER", "magnitude")
	got := infrainference.SelectCompleter()
	if _, ok := got.(*magnitude.LocalInference); !ok {
		t.Fatalf("SelectCompleter() explicit magnitude = %T, want *magnitude.LocalInference", got)
	}
	if _, ok := infrainference.SelectReasonerOrNil().(*magnitude.LocalInference); !ok {
		t.Fatalf("SelectReasonerOrNil() explicit magnitude want *magnitude.LocalInference")
	}

	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("OLLAMA_URL", "")
	t.Setenv("MAGNITUDE_URL", "http://127.0.0.1:10100/inference/v1")
	if _, ok := infrainference.SelectCompleter().(*magnitude.LocalInference); !ok {
		t.Fatalf("SelectCompleter() auto magnitude want *magnitude.LocalInference")
	}
}

func TestSelectCompleter_ClaudeCLIFallback(t *testing.T) {
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("MAGNITUDE_URL", "")
	t.Setenv("OLLAMA_URL", "")
	fakeClaudeOnPath(t)
	if !claudecli.Available() {
		t.Skip("fake claude not resolved via PATH on this platform — skipping")
	}
	got := infrainference.SelectCompleter()
	if _, ok := got.(*claudecli.ClaudeCLIInference); !ok {
		t.Fatalf("SelectCompleter() = %T, want *claudecli.ClaudeCLIInference", got)
	}
}

func TestSelectCompleter_NeitherConfigured(t *testing.T) {
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("MAGNITUDE_URL", "")
	t.Setenv("OLLAMA_URL", "")
	noPathAtAll(t)
	got := infrainference.SelectCompleter()
	if _, err := got.Complete(context.Background(), domaininference.CompletionRequest{Prompt: "hi"}); err == nil {
		t.Fatal("SelectCompleter() with neither backend configured should error on Complete")
	}
	if infrainference.SelectReasonerOrNil() != nil {
		t.Fatal("SelectReasonerOrNil() must return nil when unconfigured")
	}
}

func TestSelectReasoner_OllamaConfigured(t *testing.T) {
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("MAGNITUDE_URL", "")
	t.Setenv("OLLAMA_URL", "http://localhost:11434")
	got := infrainference.SelectReasoner()
	if _, ok := got.(*ollamainfra.OllamaLocalInference); !ok {
		t.Fatalf("SelectReasoner() = %T, want *ollama.OllamaLocalInference", got)
	}
}

func TestSelectCompleterOr_UsesCustomFallback(t *testing.T) {
	t.Setenv("UKAR_AI_PROVIDER", "")
	t.Setenv("MAGNITUDE_URL", "")
	t.Setenv("OLLAMA_URL", "")
	noPathAtAll(t)
	fallback := &stubCompleter{}
	got := infrainference.SelectCompleterOr(fallback)
	if got != domaininference.LocalInference(fallback) {
		t.Fatalf("SelectCompleterOr() = %v, want the supplied fallback %v", got, fallback)
	}
}

// stubCompleter is a minimal inference.LocalInference used only to verify
// SelectCompleterOr returns the exact value passed in, by identity.
type stubCompleter struct{}

func (s *stubCompleter) Complete(_ context.Context, _ domaininference.CompletionRequest) (string, error) {
	return "", nil
}
