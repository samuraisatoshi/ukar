package fileformat

import (
	"encoding/json"
	"fmt"
	"os"
)

// JSONGet retrieves the value at dotPath from a JSON file.
// Returns GetResult{Value: ""} (not an error) when key is absent.
func JSONGet(filePath, key string) (GetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return GetResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return GetResult{}, fmt.Errorf("parse: %w", err)
	}
	v, _ := nestedGet(doc, key)
	val := ""
	if v != nil {
		val = fmt.Sprintf("%v", v)
	}
	return GetResult{FilePath: filePath, Key: key, Value: val}, nil
}

// JSONSet sets or creates the value at dotPath in a JSON file.
// Writes atomically (temp file + rename), preserving structure.
func JSONSet(filePath, key, value string) (SetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SetResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SetResult{}, fmt.Errorf("parse: %w", err)
	}
	if err := nestedSet(doc, key, value); err != nil {
		return SetResult{}, fmt.Errorf("set %q: %w", key, err)
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return SetResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := atomicWrite(filePath, out, 0o600); err != nil {
		return SetResult{}, fmt.Errorf("write: %w", err)
	}
	return SetResult{FilePath: filePath, Key: key, Value: value}, nil
}
