package agentshttp_test

// test_helpers_test.go — copies of httpapi casing helpers needed by casing_cd715_test.go.

import (
	"encoding/json"
	"testing"
)

func mustMarshal(t *testing.T, v any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func assertKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if _, ok := m[key]; !ok {
		t.Errorf("missing key %q in response", key)
	}
}

func refuseKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	if _, ok := m[key]; ok {
		t.Errorf("unexpected key %q in response", key)
	}
}
