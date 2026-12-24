package iacapp

import (
	"context"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// ConfigPorts bundles the configuration-related ports ConfigService depends on.
// Grouping the fine-grained ISP interfaces keeps the constructor signature
// small while depending only on abstractions.
type ConfigPorts struct {
	Config iac.ConfigRepo
}

// ConfigService implements config key use cases: upsert, matrix, parity,
// promote, and preflight. It depends only on iac.ConfigRepo and iac.Clock.
type ConfigService struct {
	ports ConfigPorts
	clock iac.Clock
}

// NewConfigService wires a ConfigService with the given ports and clock.
func NewConfigService(ports ConfigPorts, clock iac.Clock) *ConfigService {
	return &ConfigService{ports: ports, clock: clock}
}

// Upsert validates the key via iac.NewConfigKey and persists it.
// Returns iac.ErrEmptyName if name is empty, iac.ErrInvalidEnv if env is not
// recognised, iac.ErrMissingContext if any governance field is absent.
func (s *ConfigService) Upsert(
	ctx context.Context,
	name string,
	env iac.ConfigEnv,
	value string,
	secret bool,
	description, owner, justification string,
) error {
	key, err := iac.NewConfigKey(name, env, value, secret, description, owner, justification)
	if err != nil {
		return err
	}
	return s.ports.Config.Upsert(ctx, key)
}

// List returns all ConfigKeys for the given environment.
func (s *ConfigService) List(ctx context.Context, env iac.ConfigEnv) ([]iac.ConfigKey, error) {
	return s.ports.Config.List(ctx, env)
}

// Matrix builds the cross-product name×env by calling List for each supplied
// env and assembling the results into a ConfigMatrix. Keys absent in a given
// env are simply missing from the inner map — no ErrNotFound is raised.
func (s *ConfigService) Matrix(ctx context.Context, envs []iac.ConfigEnv) (iac.ConfigMatrix, error) {
	matrix := make(iac.ConfigMatrix)
	for _, env := range envs {
		keys, err := s.ports.Config.List(ctx, env)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			if matrix[k.Name] == nil {
				matrix[k.Name] = make(map[iac.ConfigEnv]iac.ConfigKey)
			}
			matrix[k.Name][env] = k
		}
	}
	return matrix, nil
}

// ParityCheck scans the ConfigMatrix for cross-environment gaps and returns one
// ParityResult per key name that has violations. Results are sorted by name for
// deterministic output.
//
// Missing: envs where the key is absent entirely.
// Divergent: envs where the NON-SECRET value differs from the canonical value
// (the value of the first non-secret instance found in envs order). Secret keys
// are compared by presence only — their values are never inspected.
func (s *ConfigService) ParityCheck(ctx context.Context, envs []iac.ConfigEnv) ([]iac.ParityResult, error) {
	matrix, err := s.Matrix(ctx, envs)
	if err != nil {
		return nil, err
	}

	// Stable iteration over matrix names.
	names := make([]string, 0, len(matrix))
	for name := range matrix {
		names = append(names, name)
	}
	sort.Strings(names)

	var results []iac.ParityResult
	for _, name := range names {
		envMap := matrix[name]

		// Canonical = value of the first non-secret key in envs order.
		var canonical string
		var hasCanonical bool
		for _, env := range envs {
			if k, ok := envMap[env]; ok && !k.Secret {
				canonical = k.Value
				hasCanonical = true
				break
			}
		}

		var missing, divergent []iac.ConfigEnv
		for _, env := range envs {
			k, present := envMap[env]
			if !present {
				missing = append(missing, env)
				continue
			}
			// Secret instances: presence confirmed; no value comparison.
			if k.Secret {
				continue
			}
			if hasCanonical && k.Value != canonical {
				divergent = append(divergent, env)
			}
		}

		if len(missing) > 0 || len(divergent) > 0 {
			results = append(results, iac.ParityResult{
				Name:      name,
				Missing:   missing,
				Divergent: divergent,
			})
		}
	}

	return results, nil
}

// Promote copies the key identified by name+from into env to, creating or
// updating the destination entry. Returns iac.ErrNotFound if the source key
// does not exist in from.
func (s *ConfigService) Promote(ctx context.Context, name string, from, to iac.ConfigEnv) error {
	src, err := s.ports.Config.Get(ctx, name, from)
	if err != nil {
		return err // propagates iac.ErrNotFound unchanged
	}
	dst, err := iac.NewConfigKey(name, to, src.Value, src.Secret, src.Description, src.Owner, src.Justification)
	if err != nil {
		return err
	}
	return s.ports.Config.Upsert(ctx, dst)
}

// Preflight lists problems for the given environment that would prevent a safe
// apply:
//   - A secret key with a non-empty plaintext value (value must be empty; the
//     real secret is injected at runtime from a secrets manager).
//   - A key with an empty name (defensive; NewConfigKey guards against this at
//     write time, but stale data in the store may violate the invariant).
//
// Returns an empty (nil) slice when no problems are found.
func (s *ConfigService) Preflight(ctx context.Context, env iac.ConfigEnv) ([]string, error) {
	keys, err := s.ports.Config.List(ctx, env)
	if err != nil {
		return nil, err
	}

	var problems []string
	for _, k := range keys {
		if k.Name == "" {
			problems = append(problems, "config key has empty name")
		}
		if k.Secret && k.Value != "" {
			problems = append(problems, fmt.Sprintf(
				"secret key %q has non-empty plaintext value in env %s", k.Name, env,
			))
		}
	}
	return problems, nil
}
