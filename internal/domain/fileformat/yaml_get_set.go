package fileformat

import (
	"bytes"
	"fmt"
	"os"
	"gopkg.in/yaml.v3"
)

const yamlAnchorLimit = 10

// YAMLGet retrieves the value at dotPath from a YAML file.
// Returns GetResult{Value: ""} (not an error) when key is absent.
// Rejects YAML anchor bombs (>10 aliases) before parsing.
func YAMLGet(filePath, key string) (GetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return GetResult{}, fmt.Errorf("read: %w", err)
	}
	if err := checkYAMLAnchors(raw); err != nil {
		return GetResult{}, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return GetResult{}, fmt.Errorf("parse: %w", err)
	}
	v, _ := nestedGet(doc, key)
	val := ""
	if v != nil {
		val = fmt.Sprintf("%v", v)
	}
	return GetResult{FilePath: filePath, Key: key, Value: val}, nil
}

// YAMLSet sets or creates the value at dotPath in a YAML file.
// Writes atomically (temp file + rename). Rejects anchor bombs.
func YAMLSet(filePath, key, value string) (SetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SetResult{}, fmt.Errorf("read: %w", err)
	}
	if err := checkYAMLAnchors(raw); err != nil {
		return SetResult{}, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return SetResult{}, fmt.Errorf("parse: %w", err)
	}
	if doc == nil {
		doc = make(map[string]any)
	}
	if err := nestedSet(doc, key, value); err != nil {
		return SetResult{}, fmt.Errorf("set %q: %w", key, err)
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return SetResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := atomicWrite(filePath, out, 0o600); err != nil {
		return SetResult{}, fmt.Errorf("write: %w", err)
	}
	return SetResult{FilePath: filePath, Key: key, Value: value}, nil
}

// checkYAMLAnchors rejects documents with more than yamlAnchorLimit anchor
// definitions (&alias) as a defence against YAML anchor bombs.
// The check is done on the raw bytes to avoid the cost of a full parse.
func checkYAMLAnchors(raw []byte) error {
	count := bytes.Count(raw, []byte("&"))
	// A bare '&' on its own (e.g. shell escapes) might false-positive; we also
	// count '<<' merge keys via alias references (*alias) as additional signal,
	// but the anchor definition count alone is the authoritative gate.
	if count > yamlAnchorLimit {
		return fmt.Errorf("YAML_ANCHOR_LIMIT_EXCEEDED: %d anchor definitions found (max %d)", count, yamlAnchorLimit)
	}
	// Also check for alias references to catch pure-reference bombs
	aliasCount := bytes.Count(raw, []byte("*"))
	if aliasCount > yamlAnchorLimit {
		return fmt.Errorf("YAML_ANCHOR_LIMIT_EXCEEDED: %d alias references found (max %d)", aliasCount, yamlAnchorLimit)
	}
	return nil
}
