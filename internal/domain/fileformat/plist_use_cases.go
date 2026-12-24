package fileformat

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"howett.net/plist"
)

// PlistGet retrieves the string value of a top-level key from a plist file.
func PlistGet(filePath, key string) (GetResult, error) {
	doc, err := plistDecode(filePath)
	if err != nil {
		return GetResult{}, err
	}
	v, ok := doc[key]
	if !ok {
		return GetResult{}, fmt.Errorf("key %q not found", key)
	}
	return GetResult{FilePath: filePath, Key: key, Value: fmt.Sprintf("%v", v)}, nil
}

// PlistSet writes a string value for a top-level key in a plist file.
func PlistSet(filePath, key, value string) (SetResult, error) {
	doc, err := plistDecode(filePath)
	if err != nil && !os.IsNotExist(err) {
		return SetResult{}, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	doc[key] = value
	if err := plistEncode(filePath, doc); err != nil {
		return SetResult{}, err
	}
	return SetResult{FilePath: filePath, Key: key, Value: value}, nil
}

// PlistDeleteKey removes a top-level key from a plist file.
func PlistDeleteKey(filePath, key string) (DeleteResult, error) {
	doc, err := plistDecode(filePath)
	if err != nil {
		return DeleteResult{}, err
	}
	_, existed := doc[key]
	delete(doc, key)
	if err := plistEncode(filePath, doc); err != nil {
		return DeleteResult{}, err
	}
	return DeleteResult{FilePath: filePath, Key: key, Deleted: existed}, nil
}

// PlistListKeys returns all top-level keys of a plist file.
func PlistListKeys(filePath string) (SchemaResult, error) {
	doc, err := plistDecode(filePath)
	if err != nil {
		return SchemaResult{}, err
	}
	keys := make([]KeyEntry, 0, len(doc))
	for k, v := range doc {
		keys = append(keys, KeyEntry{Key: k, Type: plistTypeName(v)})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return SchemaResult{FilePath: filePath, Keys: keys}, nil
}

// PlistSchema is an alias for PlistListKeys.
func PlistSchema(filePath string) (SchemaResult, error) {
	return PlistListKeys(filePath)
}

// PlistSearch finds key-value pairs whose string representation matches pattern.
func PlistSearch(filePath, pattern string) (SearchResult, error) {
	doc, err := plistDecode(filePath)
	if err != nil {
		return SearchResult{}, err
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

// ── helpers ───────────────────────────────────────────────────────────────────

func plistDecode(filePath string) (map[string]any, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if _, err := plist.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return doc, nil
}

func plistEncode(filePath string, doc map[string]any) error {
	out, err := plist.MarshalIndent(doc, plist.XMLFormat, "\t")
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(filePath, out, 0o600); err != nil { //nolint:gosec
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func plistTypeName(v any) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case bool:
		return "boolean"
	case uint64, int64, float64:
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
