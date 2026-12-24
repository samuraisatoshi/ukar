// Package testutil provides shared test helpers for httpapi_test package.
package testutil

import (
	"encoding/json"
	"testing"
)

// MustMarshal marshals v to JSON and returns it as a map. Fails t on error.
func MustMarshal(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	return out
}

// AssertKey fails t if key is absent from m.
func AssertKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if _, ok := m[key]; !ok {
		t.Errorf("missing key %q; got keys: %v", key, MapKeys(m))
	}
}

// RefuseKey fails t if key is present in m (PascalCase leak check).
func RefuseKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if _, ok := m[key]; ok {
		t.Errorf("unexpected PascalCase key %q present", key)
	}
}

// MapKeys returns the keys of m as a slice.
func MapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
