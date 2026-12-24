package fileformat

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// TOMLGet retrieves the string value of a top-level key from a TOML file.
func TOMLGet(filePath, key string) (GetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return GetResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return GetResult{}, fmt.Errorf("parse: %w", err)
	}
	v, ok := doc[key]
	if !ok {
		return GetResult{}, fmt.Errorf("key %q not found", key)
	}
	return GetResult{FilePath: filePath, Key: key, Value: fmt.Sprintf("%v", v)}, nil
}

// TOMLSet writes a string value for a top-level key. Line-based to preserve comments.
func TOMLSet(filePath, key, value string) (SetResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil && !os.IsNotExist(err) {
		return SetResult{}, fmt.Errorf("read: %w", err)
	}
	lines := strings.Split(string(raw), "\n")
	prefix := key + " ="
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) || strings.HasPrefix(trimmed, key+"=") {
			lines[i] = key + " = " + tomlValueLiteral(value)
			found = true
			break
		}
	}
	if !found {
		lines = append(lines, key+" = "+tomlValueLiteral(value))
	}
	out := strings.Join(lines, "\n")
	if err := os.WriteFile(filePath, []byte(out), 0o600); err != nil { //nolint:gosec
		return SetResult{}, fmt.Errorf("write: %w", err)
	}
	return SetResult{FilePath: filePath, Key: key, Value: value}, nil
}

// TOMLDeleteKey removes a top-level key from a TOML file.
func TOMLDeleteKey(filePath, key string) (DeleteResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return DeleteResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return DeleteResult{}, fmt.Errorf("parse: %w", err)
	}
	_, existed := doc[key]
	delete(doc, key)
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
		return DeleteResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(filePath, buf.Bytes(), 0o600); err != nil { //nolint:gosec
		return DeleteResult{}, fmt.Errorf("write: %w", err)
	}
	return DeleteResult{FilePath: filePath, Key: key, Deleted: existed}, nil
}

// TOMLListKeys returns all top-level keys from a TOML file.
func TOMLListKeys(filePath string) (SchemaResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SchemaResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return SchemaResult{}, fmt.Errorf("parse: %w", err)
	}
	keys := make([]KeyEntry, 0, len(doc))
	for k, v := range doc {
		keys = append(keys, KeyEntry{Key: k, Type: tomlTypeName(v)})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return SchemaResult{FilePath: filePath, Keys: keys}, nil
}

// TOMLSchema infers the schema of a TOML file (same as list-keys).
func TOMLSchema(filePath string) (SchemaResult, error) {
	return TOMLListKeys(filePath)
}

// TOMLSearch finds key-value pairs whose string representation matches pattern.
func TOMLSearch(filePath, pattern string) (SearchResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SearchResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return SearchResult{}, fmt.Errorf("parse: %w", err)
	}
	var matches []SearchMatch
	for k, v := range doc {
		repr := fmt.Sprintf("%v", v)
		if strings.Contains(k, pattern) || strings.Contains(repr, pattern) {
			matches = append(matches, SearchMatch{Key: k, Value: repr})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Key < matches[j].Key })
	return SearchResult{FilePath: filePath, Pattern: pattern, Matches: matches}, nil
}

func tomlTypeName(v any) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case bool:
		return "boolean"
	case int64, float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func tomlValueLiteral(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
