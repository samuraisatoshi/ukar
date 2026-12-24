package iac

import "github.com/samuraisatoshi/ukar/internal/domain/shared"

// ConfigKey is a single configuration entry scoped to a specific deployment
// environment. Secret marks values that must be injected from a secrets manager
// rather than stored or transmitted as plain text.
//
// The three governance context fields (Description, Owner, Justification) are
// mandatory — a ConfigKey without context cannot be persisted.
type ConfigKey struct {
	// Name is the configuration key identifier (e.g. "DATABASE_URL").
	Name string `json:"name"`
	// Env is the deployment environment this entry applies to.
	Env ConfigEnv `json:"env"`
	// Value is the configuration value. Must be empty for Secret keys when
	// stored at rest; the application layer substitutes the real value at
	// runtime via the secrets manager.
	Value string `json:"value"`
	// Secret, when true, means the value is sensitive and must not be stored
	// in plain text or logged.
	Secret bool `json:"secret"`
	// Description explains what this config key is used for.
	Description string `json:"description"`
	// Owner identifies the team or service responsible for this config key.
	Owner string `json:"owner"`
	// Justification explains why this config key is necessary.
	Justification string `json:"justification"`
	// Ownership carries the EP-117 shared-governance markers (owner_workspace_id,
	// consumers, platform_owned). Owner (above) remains the free-text team label;
	// OwnerWorkspaceID identifies the authoring component workspace.
	shared.Ownership
}

// unsetSentinel is the default value injected by migration for pre-existing rows.
// The application layer rejects this value as equivalent to empty.
const unsetSentinel = "UNSET"

// Validate returns ErrMissingContext when any governance field is empty or "UNSET".
func (k ConfigKey) Validate() error {
	empty := func(s string) bool { return s == "" || s == unsetSentinel }
	if empty(k.Description) || empty(k.Owner) || empty(k.Justification) {
		return ErrMissingContext
	}
	return nil
}

// NewConfigKey constructs a validated ConfigKey.
//
// Validation rules:
//   - name must be non-empty (ErrEmptyName).
//   - env must be a recognised deployment environment (ErrInvalidEnv).
//   - description, owner, justification must be non-empty and not "UNSET" (ErrMissingContext).
func NewConfigKey(name string, env ConfigEnv, value string, secret bool, description, owner, justification string) (ConfigKey, error) {
	if name == "" {
		return ConfigKey{}, ErrEmptyName
	}
	if !env.Valid() {
		return ConfigKey{}, ErrInvalidEnv
	}
	k := ConfigKey{
		Name: name, Env: env, Value: value, Secret: secret,
		Description: description, Owner: owner, Justification: justification,
	}
	if err := k.Validate(); err != nil {
		return ConfigKey{}, err
	}
	return k, nil
}

// Masked returns a presentation-safe copy of the key: when Secret is true its
// Value is replaced with shared.MaskedValue so the plaintext is never emitted.
// Read/transport boundaries MUST call this before serialising a ConfigKey.
func (k ConfigKey) Masked() ConfigKey {
	k.Value = shared.SecretRef{Sensitive: k.Secret}.Masked(k.Value)
	return k
}

// ConfigMatrix holds the cross-product of config key names and deployment
// environments. The outer map key is the config key name; the inner map key
// is the environment. A missing inner entry means the key is not defined for
// that environment.
type ConfigMatrix map[string]map[ConfigEnv]ConfigKey

// ParityResult summarises cross-environment parity gaps for a single config
// key name. A key has a parity violation when it is present in some
// environments but absent in others, or when non-secret values diverge across
// environments in a way that is not intentional.
type ParityResult struct {
	// Name is the config key name that has gaps.
	Name string `json:"name"`
	// Missing lists environments where the key is absent entirely.
	Missing []ConfigEnv `json:"missing"`
	// Divergent lists environments where the key's non-secret value differs
	// from the canonical (first-encountered) value across environments.
	Divergent []ConfigEnv `json:"divergent"`
}
