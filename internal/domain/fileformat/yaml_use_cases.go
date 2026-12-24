package fileformat

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// YAMLAddComment adds an inline comment to the key in a YAML file.
// It uses a line-scan approach to preserve formatting.
func YAMLAddComment(filePath, key, comment string) (CommentResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return CommentResult{}, fmt.Errorf("read: %w", err)
	}
	lines := strings.Split(string(raw), "\n")
	prefix := key + ":"
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			// strip any existing inline comment
			base := line
			if idx := strings.Index(base, " #"); idx >= 0 {
				base = base[:idx]
			}
			lines[i] = strings.TrimRight(base, " \t") + " # " + comment
			found = true
			break
		}
	}
	if !found {
		return CommentResult{}, fmt.Errorf("key %q not found", key)
	}
	if err := os.WriteFile(filePath, []byte(strings.Join(lines, "\n")), 0o600); err != nil { //nolint:gosec
		return CommentResult{}, fmt.Errorf("write: %w", err)
	}
	return CommentResult{FilePath: filePath, Key: key, Comment: comment}, nil
}

// YAMLDeleteKey removes a top-level key from a YAML file.
func YAMLDeleteKey(filePath, key string) (DeleteResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return DeleteResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return DeleteResult{}, fmt.Errorf("parse: %w", err)
	}
	_, existed := doc[key]
	delete(doc, key)
	out, err := yaml.Marshal(doc)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(filePath, out, 0o600); err != nil { //nolint:gosec
		return DeleteResult{}, fmt.Errorf("write: %w", err)
	}
	return DeleteResult{FilePath: filePath, Key: key, Deleted: existed}, nil
}

// YAMLListKeys returns all top-level keys from a YAML file.
func YAMLListKeys(filePath string) (SchemaResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SchemaResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return SchemaResult{}, fmt.Errorf("parse: %w", err)
	}
	keys := make([]KeyEntry, 0, len(doc))
	for k, v := range doc {
		keys = append(keys, KeyEntry{Key: k, Type: yamlTypeName(v)})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return SchemaResult{FilePath: filePath, Keys: keys}, nil
}

// YAMLSchema infers the schema of a YAML file (same as list-keys).
func YAMLSchema(filePath string) (SchemaResult, error) {
	return YAMLListKeys(filePath)
}

// YAMLSearch finds key-value pairs whose string representation matches pattern.
func YAMLSearch(filePath, pattern string) (SearchResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SearchResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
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

func yamlTypeName(v any) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case bool:
		return "boolean"
	case int, int64, float64:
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
