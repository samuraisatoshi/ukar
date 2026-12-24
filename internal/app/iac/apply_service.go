package iacapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// ApplyPorts bundles the ports ApplyService depends on.
type ApplyPorts struct {
	Domains iac.DomainRepo
	Drifts  iac.DriftRepo
}

// ApplyService manages IaC domain lifecycle transitions: apply, drift-mark,
// and fail. Each operation validates the FSM transition via iac.CanApply before
// mutating state; an invalid transition returns iac.ErrInvalidTransition.
type ApplyService struct {
	ports ApplyPorts
	clock iac.Clock
}

// NewApplyService wires an ApplyService with the given ports and clock.
func NewApplyService(ports ApplyPorts, clock iac.Clock) *ApplyService {
	return &ApplyService{ports: ports, clock: clock}
}

// Apply transitions the named domain to the applied state. It validates the
// current → applied transition via iac.CanApply and persists the updated domain.
// Returns iac.ErrNotFound if the domain is absent, iac.ErrInvalidTransition if
// the current status does not allow an apply.
func (s *ApplyService) Apply(ctx context.Context, name string) error {
	d, err := s.ports.Domains.Get(ctx, name)
	if err != nil {
		return err
	}
	if !iac.CanApply(d.Status, iac.DomainStatusApplied) {
		return iac.ErrInvalidTransition
	}
	d.Status = iac.DomainStatusApplied
	return s.ports.Domains.Save(ctx, d)
}

// MarkDrifted transitions the named domain to the drifted state, but only when
// the latest DriftReport is not clean. If the report is clean, MarkDrifted is a
// no-op (returns nil). Returns iac.ErrInvalidTransition if the current status
// does not allow the drifted transition.
func (s *ApplyService) MarkDrifted(ctx context.Context, name string) error {
	report, err := s.ports.Drifts.Latest(ctx, name)
	if err != nil {
		return err
	}
	if report.Clean() {
		return nil // no drift present — nothing to mark
	}
	d, err := s.ports.Domains.Get(ctx, name)
	if err != nil {
		return err
	}
	if !iac.CanApply(d.Status, iac.DomainStatusDrifted) {
		return iac.ErrInvalidTransition
	}
	d.Status = iac.DomainStatusDrifted
	return s.ports.Domains.Save(ctx, d)
}

// Fail transitions the named domain to the failed state. Validates the current
// → failed transition via iac.CanApply. Returns iac.ErrInvalidTransition if the
// transition is not permitted from the current status.
func (s *ApplyService) Fail(ctx context.Context, name string) error {
	d, err := s.ports.Domains.Get(ctx, name)
	if err != nil {
		return err
	}
	if !iac.CanApply(d.Status, iac.DomainStatusFailed) {
		return iac.ErrInvalidTransition
	}
	d.Status = iac.DomainStatusFailed
	return s.ports.Domains.Save(ctx, d)
}
