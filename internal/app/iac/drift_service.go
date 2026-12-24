package iacapp

import (
	"context"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// DriftPorts bundles the ports DriftService depends on.
type DriftPorts struct {
	Domains   iac.DomainRepo
	Inspector iac.Inspector
	Drifts    iac.DriftRepo
}

// DriftService detects configuration drift between desired state (from the
// domain repo) and live observed state (via the Inspector) and persists the
// results to the DriftRepo.
type DriftService struct {
	ports DriftPorts
	clock iac.Clock
}

// NewDriftService wires a DriftService with the given ports and clock.
func NewDriftService(ports DriftPorts, clock iac.Clock) *DriftService {
	return &DriftService{ports: ports, clock: clock}
}

// Detect observes the live state for the named domain, diffs it against the
// desired state stored in the repo, persists the resulting DriftReport, and
// returns it. Drift entries are keyed by Resource.Name:
//
//   - Added: resource is present in the live infra but absent in the desired
//     state (one Drift per resource).
//   - Removed: resource is declared in the desired state but absent from live
//     infra (one Drift per resource).
//   - Changed: resource is present in both but one or more Attrs differ
//     (one Drift per divergent attribute; Field = attr key, Want = desired
//     value, Got = observed value).
//
// Fail-fast: if Inspector is nil → iac.ErrInspectorUnavailable (never
// fabricate observed state).
func (s *DriftService) Detect(ctx context.Context, name string) (iac.DriftReport, error) {
	if s.ports.Inspector == nil {
		return iac.DriftReport{}, iac.ErrInspectorUnavailable
	}

	desired, err := s.ports.Domains.Get(ctx, name)
	if err != nil {
		return iac.DriftReport{}, err
	}

	observed, err := s.ports.Inspector.Observe(ctx, name)
	if err != nil {
		return iac.DriftReport{}, err
	}

	// Index resources by name for O(1) lookup.
	desiredMap := make(map[string]iac.Resource, len(desired.Resources))
	for _, r := range desired.Resources {
		desiredMap[r.Name] = r
	}
	observedMap := make(map[string]iac.Resource, len(observed.Resources))
	for _, r := range observed.Resources {
		observedMap[r.Name] = r
	}

	var drifts []iac.Drift

	// Added: in live infra but not in desired state.
	for rName := range observedMap {
		if _, exists := desiredMap[rName]; !exists {
			drifts = append(drifts, iac.Drift{
				Domain:   name,
				Resource: rName,
				Kind:     iac.DriftKindAdded,
			})
		}
	}

	// Removed: in desired state but not in live infra.
	for rName := range desiredMap {
		if _, exists := observedMap[rName]; !exists {
			drifts = append(drifts, iac.Drift{
				Domain:   name,
				Resource: rName,
				Kind:     iac.DriftKindRemoved,
			})
		}
	}

	// Changed: resource present in both; diff each attribute.
	for rName, desR := range desiredMap {
		obsR, exists := observedMap[rName]
		if !exists {
			continue
		}
		// Build union of attr keys for a complete diff.
		allAttrs := make(map[string]struct{}, len(desR.Attrs)+len(obsR.Attrs))
		for k := range desR.Attrs {
			allAttrs[k] = struct{}{}
		}
		for k := range obsR.Attrs {
			allAttrs[k] = struct{}{}
		}
		for attr := range allAttrs {
			want := desR.Attrs[attr]
			got := obsR.Attrs[attr]
			if want != got {
				drifts = append(drifts, iac.Drift{
					Domain:   name,
					Resource: rName,
					Kind:     iac.DriftKindChanged,
					Field:    attr,
					Want:     want,
					Got:      got,
				})
			}
		}
	}

	// Sort for deterministic output (map iteration order is not guaranteed).
	sort.Slice(drifts, func(i, j int) bool {
		if drifts[i].Resource != drifts[j].Resource {
			return drifts[i].Resource < drifts[j].Resource
		}
		return drifts[i].Field < drifts[j].Field
	})

	report := iac.DriftReport{Drifts: drifts}
	if err := s.ports.Drifts.Save(ctx, name, report); err != nil {
		return iac.DriftReport{}, err
	}
	return report, nil
}

// Latest delegates to DriftRepo.Latest and returns the most recently saved
// DriftReport for the named domain.
func (s *DriftService) Latest(ctx context.Context, name string) (iac.DriftReport, error) {
	return s.ports.Drifts.Latest(ctx, name)
}
