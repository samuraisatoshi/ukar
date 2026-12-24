package docsummary

import (
	"context"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// guardMatcher marks the listed paths as sensitive. It records each path that it checks.
type guardMatcher struct {
	rules map[string]string
	calls []string
}

func (f *guardMatcher) Match(path string) (string, bool) {
	f.calls = append(f.calls, path)
	rule, ok := f.rules[path]
	return rule, ok
}

// guardMasker replaces its secret with [MASKED]. With empty set, it returns an empty text.
type guardMasker struct {
	secret string
	empty  bool
	calls  []string
}

func (f *guardMasker) Mask(text string) string {
	f.calls = append(f.calls, text)
	if f.empty {
		return ""
	}
	return strings.ReplaceAll(text, f.secret, "[MASKED]")
}

// guardPolicy returns err for every model. It records each model that it checks.
type guardPolicy struct {
	err   error
	calls []string
}

func (f *guardPolicy) Allow(model string) error {
	f.calls = append(f.calls, model)
	return f.err
}

// guardModel is a SummaryModel that records each request and returns a fixed answer.
type guardModel struct {
	name string
	out  string
	err  error
	got  []ds.ModelRequest
}

func (f *guardModel) Generate(_ context.Context, req ds.ModelRequest) (string, error) {
	f.got = append(f.got, req)
	return f.out, f.err
}

func (f *guardModel) Name() string { return f.name }

// guardSecret is the secret text that the fake masker removes.
const guardSecret = "sk-live-0123456789"

// guardFixture builds a guard over a matcher that refuses .env and a masker that removes guardSecret.
type guardFixture struct {
	guard   *EgressGuard
	matcher *guardMatcher
	masker  *guardMasker
	policy  *guardPolicy
}

func guardNewFixture(t *testing.T) guardFixture {
	t.Helper()
	f := guardFixture{
		matcher: &guardMatcher{rules: map[string]string{".env": "dotenv", "keys/id.pem": "pem-key"}},
		masker:  &guardMasker{secret: guardSecret},
		policy:  &guardPolicy{},
	}
	g, err := NewEgressGuard(f.matcher, f.masker, f.policy)
	if err != nil {
		t.Fatal(err)
	}
	f.guard = g
	return f
}

// guardRequest builds a model request with fixed limits.
func guardRequest(t *testing.T, model, system, prompt string) ds.ModelRequest {
	t.Helper()
	req, err := ds.NewModelRequest(model, system, prompt, 256, 0.2, 7)
	if err != nil {
		t.Fatal(err)
	}
	return req
}
