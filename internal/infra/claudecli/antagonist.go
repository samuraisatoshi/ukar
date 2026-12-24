package claudecli

import (
	"context"
	"errors"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// ErrAntagonistBackendUnavailable is returned by the fallback backend when no
// Haiku-capable inference route exists on this host.
var ErrAntagonistBackendUnavailable = errors.New("claudecli: antagonist requires the claude CLI (Haiku-capable backend), which is not on PATH")

// AntagonistInference selects the backend for the post-production antagonist
// (CD-ANTAGONIST-SKILL-CONTRACT).
//
// Why this exists as its own selector instead of reusing the reasoner the
// kanban-intel composition root already builds: that reasoner prefers Ollama
// whenever OLLAMA_URL is set, and the Ollama backend cannot serve
// kbapp.AntagonistModel. Pinning the model string while accepting whatever
// backend the caller happened to wire would satisfy "the model is pinned to
// Haiku" on paper and produce a permanently indeterminate gate on every
// Ollama-configured host — the model has to be reachable, not merely named.
//
// When the claude CLI is absent this returns a backend that always errors,
// which AntagonistService maps to an indeterminate verdict. That is deliberate:
// a host that cannot run the antagonist must surface an unresolved check, not a
// clean one.
func AntagonistInference() inference.LocalInference {
	if !Available() {
		return unavailableInference{}
	}
	return New()
}

// unavailableInference fails every call, so a missing backend degrades to
// "indeterminate" rather than to silence.
type unavailableInference struct{}

func (unavailableInference) Complete(context.Context, inference.CompletionRequest) (string, error) {
	return "", ErrAntagonistBackendUnavailable
}
