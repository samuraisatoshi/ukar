package docsummary

import (
	"context"
	"fmt"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// EgressGuard keeps a sensitive file and a secret away from a model. It holds three ports and no state.
type EgressGuard struct {
	matcher ds.SensitiveMatcher
	masker  ds.SecretMasker
	policy  ds.EgressPolicy
}

// NewEgressGuard needs the three ports. A nil port is an error that names the port.
func NewEgressGuard(m ds.SensitiveMatcher, s ds.SecretMasker, p ds.EgressPolicy) (*EgressGuard, error) {
	if err := guardPorts(m, s, p); err != nil {
		return nil, err
	}
	return &EgressGuard{matcher: m, masker: s, policy: p}, nil
}

func guardPorts(m ds.SensitiveMatcher, s ds.SecretMasker, p ds.EgressPolicy) error {
	switch {
	case m == nil:
		return fmt.Errorf("%w: sensitive matcher is nil", ds.ErrInvalid)
	case s == nil:
		return fmt.Errorf("%w: secret masker is nil", ds.ErrInvalid)
	case p == nil:
		return fmt.Errorf("%w: egress policy is nil", ds.ErrInvalid)
	}
	return nil
}

// ready fails for a nil guard or a zero value guard, so that a wrapper never panics.
func (g *EgressGuard) ready() error {
	if g == nil {
		return fmt.Errorf("%w: egress guard is nil", ds.ErrInvalid)
	}
	return guardPorts(g.matcher, g.masker, g.policy)
}

// WrapReader returns a reader that refuses a sensitive file. The inner reader never gets a sensitive target.
func (g *EgressGuard) WrapReader(inner ds.SourceReader) ds.SourceReader {
	return guardedReader{guard: g, inner: inner}
}

// WrapModel returns a model that asks the egress policy first and masks secrets in every request.
func (g *EgressGuard) WrapModel(inner ds.SummaryModel) ds.SummaryModel {
	return guardedModel{guard: g, inner: inner}
}

// refuse names the rule when the path is sensitive. The error holds no text of the file.
func (g *EgressGuard) refuse(target, path string) error {
	rule, sensitive := g.matcher.Match(path)
	if !sensitive {
		return nil
	}
	if path == target {
		return fmt.Errorf("%w: rule %q refuses %q", ds.ErrSensitiveSource, rule, target)
	}
	return fmt.Errorf("%w: rule %q refuses %q, the path of target %q", ds.ErrSensitiveSource, rule, path, target)
}

type guardedReader struct {
	guard *EgressGuard
	inner ds.SourceReader
}

var _ ds.SourceReader = guardedReader{}

// Read checks the target before the read and the resolved path after it, because a ref hides its path.
func (r guardedReader) Read(ctx context.Context, target string) (ds.Source, error) {
	if err := r.guard.ready(); err != nil {
		return ds.Source{}, fmt.Errorf("docsummary: guarded read of %q: %w", target, err)
	}
	if r.inner == nil {
		return ds.Source{}, fmt.Errorf("%w: inner source reader is nil, target %q", ds.ErrInvalid, target)
	}
	if err := r.guard.refuse(target, target); err != nil {
		return ds.Source{}, err
	}
	src, err := r.inner.Read(ctx, target)
	if err != nil {
		return ds.Source{}, err
	}
	if err := r.guard.refuse(target, src.Path()); err != nil {
		return ds.Source{}, err
	}
	return src, nil
}

type guardedModel struct {
	guard *EgressGuard
	inner ds.SummaryModel
}

var _ ds.SummaryModel = guardedModel{}

// Generate asks the policy, then masks the system text and the prompt, then calls the inner model.
func (m guardedModel) Generate(ctx context.Context, req ds.ModelRequest) (string, error) {
	if err := m.guard.ready(); err != nil {
		return "", fmt.Errorf("docsummary: guarded model %q: %w", req.Model(), err)
	}
	if m.inner == nil {
		return "", fmt.Errorf("%w: inner summary model is nil, model %q", ds.ErrInvalid, req.Model())
	}
	if err := m.guard.policy.Allow(req.Model()); err != nil {
		return "", fmt.Errorf("docsummary: egress policy refused model %q: %w", req.Model(), err)
	}
	masked, err := ds.NewModelRequest(req.Model(), m.guard.masker.Mask(req.System()), m.guard.masker.Mask(req.Prompt()),
		req.MaxTokens(), req.Temperature(), req.Seed())
	if err == nil && req.TopP() > 0 {
		masked, err = masked.WithSampling(req.TopP(), req.TopK()) // the guard keeps the sampling of the caller
	}
	if err != nil {
		return "", fmt.Errorf("docsummary: build the masked request for model %q: %w", req.Model(), err)
	}
	return m.inner.Generate(ctx, masked)
}

// Name is the name of the inner model. A nil inner model has no name.
func (m guardedModel) Name() string {
	if m.inner == nil {
		return ""
	}
	return m.inner.Name()
}
