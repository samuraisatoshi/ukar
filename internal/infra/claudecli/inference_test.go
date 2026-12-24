package claudecli

import (
	"context"
	"os"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// TestClaudeCLIInference_LiveAuth is opt-in (UKAR_CLAUDECLI_LIVE=1) because it
// shells out to the real claude binary and costs tokens. It exists because a
// fake spy would only prove argument plumbing — the actual bug this card
// fixes (--bare failing to resolve the terminal's stored credentials, even
// when a plain `claude -p` in the same environment authenticates fine) can
// only be caught by a real subprocess call. CD-CLAUDECLI-DROP-BARE-FLAG.
func TestClaudeCLIInference_LiveAuth(t *testing.T) {
	if os.Getenv("UKAR_CLAUDECLI_LIVE") != "1" {
		t.Skip("set UKAR_CLAUDECLI_LIVE=1 to validate real CLI authentication")
	}
	if !Available() {
		t.Skip("claude CLI not on PATH")
	}

	got, err := New().Complete(context.Background(), inference.CompletionRequest{
		Prompt: "diga apenas OK",
	})
	if err != nil {
		t.Fatalf("Complete() failed — if this says \"Not logged in\", --bare crept back in or this "+
			"machine's claude CLI session expired: %v", err)
	}
	if got == "" {
		t.Fatal("Complete() returned an empty result with no error")
	}
}
