// Package model is the SummaryModel adapter over the LocalInference port.
// It imports the docsummary domain, the inference domain and the standard library only.
package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	// DefaultModel is the local model that Name returns unless WithDefaultModel changes it.
	DefaultModel = "gemma4:12b-mlx"
	// CallTimeout is the longest time that one Generate call may take. The slowest call of the live check took 39 s
	// on a 6k-token document, and the largest source (60,000 characters, about 15k tokens) takes about 75 s: 90 s covers it.
	CallTimeout = 90 * time.Second
)

// OllamaSummaryModel implements ds.SummaryModel. It never falls back to another model.
type OllamaSummaryModel struct {
	inf          inference.LocalInference
	policy       ds.EgressPolicy
	defaultModel string
	timeout      time.Duration
}

var _ ds.SummaryModel = (*OllamaSummaryModel)(nil)

// Option changes one setting of the adapter.
type Option func(*OllamaSummaryModel)

// WithTimeout sets the call timeout. Tests use it; production keeps CallTimeout.
func WithTimeout(d time.Duration) Option {
	return func(m *OllamaSummaryModel) { m.timeout = d }
}

// WithDefaultModel sets the name that Name returns.
func WithDefaultModel(name string) Option {
	return func(m *OllamaSummaryModel) { m.defaultModel = name }
}

// NewOllamaSummaryModel checks the ports and the options. A bad value wraps ds.ErrInvalid.
func NewOllamaSummaryModel(inf inference.LocalInference, policy ds.EgressPolicy, opts ...Option) (*OllamaSummaryModel, error) {
	m := &OllamaSummaryModel{inf: inf, policy: policy, defaultModel: DefaultModel, timeout: CallTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	switch {
	case m.inf == nil:
		return nil, fmt.Errorf("%w: summary model has no inference port", ds.ErrInvalid)
	case m.policy == nil:
		return nil, fmt.Errorf("%w: summary model has no egress policy", ds.ErrInvalid)
	case strings.TrimSpace(m.defaultModel) == "":
		return nil, fmt.Errorf("%w: summary model has an empty default model", ds.ErrInvalid)
	case m.timeout <= 0:
		return nil, fmt.Errorf("%w: summary model timeout %s is not positive", ds.ErrInvalid, m.timeout)
	}
	return m, nil
}

// Name returns the default model.
func (m *OllamaSummaryModel) Name() string { return m.defaultModel }

// Generate asks the policy, then calls the inference port once. A failure wraps ds.ErrModelFailed and the cause.
func (m *OllamaSummaryModel) Generate(ctx context.Context, req ds.ModelRequest) (string, error) {
	name := req.Model()
	if strings.TrimSpace(name) == "" {
		// An empty name would select the backend default and skip the egress check.
		return "", fmt.Errorf("%w: model request has no model", ds.ErrInvalid)
	}
	if err := m.policy.Allow(name); err != nil {
		return "", fmt.Errorf("summary model %q: %w", name, err)
	}
	callCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	temperature, seed := req.Temperature(), req.Seed()
	creq := inference.CompletionRequest{
		System:      req.System(),
		Prompt:      req.Prompt(),
		MaxTokens:   req.MaxTokens(),
		Temperature: &temperature,
		Seed:        &seed,
		Model:       name,
	}
	if req.TopP() > 0 {
		topP, topK := req.TopP(), req.TopK()
		creq.TopP, creq.TopK = &topP, &topK
	}
	text, err := m.inf.Complete(callCtx, creq)

	if err != nil {
		return "", m.failure(ctx, callCtx, name, err)
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%w: model %q returned an empty answer", ds.ErrModelFailed, name)
	}
	return text, nil
}

// failure wraps ds.ErrModelFailed and the cause. It names the timeout only when this adapter's deadline passed.
func (m *OllamaSummaryModel) failure(parent, call context.Context, name string, cause error) error {
	timedOut := parent.Err() == nil &&
		(errors.Is(cause, context.DeadlineExceeded) || errors.Is(call.Err(), context.DeadlineExceeded))
	if timedOut {
		return fmt.Errorf("%w: model %q timed out after %s: %w", ds.ErrModelFailed, name, m.timeout, cause)
	}
	return fmt.Errorf("%w: model %q failed (timeout %s): %w", ds.ErrModelFailed, name, m.timeout, cause)
}
