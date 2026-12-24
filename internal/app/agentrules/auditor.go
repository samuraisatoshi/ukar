// Package agentrules holds the use case that audits the instruction files of the agents.
// It imports the standard library and the agentrules domain only.
package agentrules

import (
	"context"
	"errors"
	"fmt"

	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
)

// Auditor reads the layers from a source and audits them.
type Auditor struct {
	source ds.LayerSource
	rules  []ds.ValueRule
	budget ds.Budget
}

// NewAuditor returns an auditor. A nil source is an error.
func NewAuditor(source ds.LayerSource, rules []ds.ValueRule, budget ds.Budget) (*Auditor, error) {
	if source == nil {
		return nil, fmt.Errorf("%w: the auditor needs a layer source", ds.ErrInvalid)
	}
	return &Auditor{source: source, rules: rules, budget: budget}, nil
}

// Run reads the layers and returns the report. A read error is an error and never an empty report.
func (a *Auditor) Run(ctx context.Context) (ds.Report, error) {
	layers, err := a.source.Layers(ctx)
	if err != nil {
		return ds.Report{}, fmt.Errorf("agentrules: read the layers: %w", err)
	}
	if len(layers) == 0 {
		return ds.Report{}, errors.New("agentrules: the source gave no layer to audit")
	}
	return ds.Audit(layers, a.rules, a.budget), nil
}
