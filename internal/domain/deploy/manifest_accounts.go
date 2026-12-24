package deploy

import (
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// Sentinels of the account change and of the mask guard. Callers compare with
// errors.Is. Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-SET-SA-spec.
var (
	// ErrEmptyServiceAccount is returned when set-sa or remove-sa gets an
	// account that is empty after trimming.
	ErrEmptyServiceAccount = errors.New("deploy: service account must not be empty")

	// ErrServiceAccountNotInManifest is returned when remove-sa names an
	// account that the manifest does not list.
	ErrServiceAccountNotInManifest = errors.New("deploy: service account is not in the manifest")

	// ErrMaskedSecret is returned when a manifest save holds the mask in place
	// of a secret reference. The mask is a presentation value, never stored.
	ErrMaskedSecret = errors.New("deploy: a secret env var holds the mask")
)

// AccountChange is the old and the new account list of one manifest change.
// Both lists are never nil, so they encode as [] and not as null.
type AccountChange struct {
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// Changed reports whether the new list differs from the old list.
func (c AccountChange) Changed() bool {
	if len(c.Before) != len(c.After) {
		return true
	}
	for i := range c.Before {
		if c.Before[i] != c.After[i] {
			return true
		}
	}
	return false
}

// SetServiceAccount returns the change that leaves exactly one account. It
// reads the current list and writes nothing: the caller applies After.
func SetServiceAccount(current []string, sa string) (AccountChange, error) {
	sa = strings.TrimSpace(sa)
	if sa == "" {
		return AccountChange{}, fmt.Errorf("set-sa: %w", ErrEmptyServiceAccount)
	}
	return AccountChange{Before: copyAccounts(current), After: []string{sa}}, nil
}

// RemoveServiceAccount returns the change that drops each copy of sa and keeps
// the order of the other accounts. The result may be an empty list.
func RemoveServiceAccount(current []string, sa string) (AccountChange, error) {
	sa = strings.TrimSpace(sa)
	if sa == "" {
		return AccountChange{}, fmt.Errorf("remove-sa: %w", ErrEmptyServiceAccount)
	}
	after := make([]string, 0, len(current))
	for _, have := range current {
		if strings.TrimSpace(have) != sa {
			after = append(after, have)
		}
	}
	if len(after) == len(current) {
		return AccountChange{}, fmt.Errorf("remove-sa %q: %w", sa, ErrServiceAccountNotInManifest)
	}
	return AccountChange{Before: copyAccounts(current), After: after}, nil
}

// MaskedSecretKeys returns the keys of the secret env vars whose value is the
// mask, in manifest order. It never returns a value. A non-secret env var that
// holds the text is a plain literal and is not listed.
func MaskedSecretKeys(vars []EnvVar) []string {
	var keys []string
	for _, ev := range vars {
		if ev.Secret && strings.TrimSpace(ev.Value) == shared.MaskedValue {
			keys = append(keys, ev.Key)
		}
	}
	return keys
}

func copyAccounts(in []string) []string {
	return append(make([]string, 0, len(in)), in...)
}
